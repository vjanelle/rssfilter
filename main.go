package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"

	"github.com/beevik/etree"
)

const (
	fallbackFeedURL         = "https://boingboing.net/feed"
	fallbackBlockedCreators = "Boing Boing's Shop"
	maxFeedBytes            = 8 << 20 // 8 MiB of feed response data.
)

var errFeedTooLarge = errors.New("upstream RSS feed exceeds size limit")

var rootPage = template.Must(template.New("root").Parse(`<h1>RSS Feed Proxy</h1>
<p>Use <code>/proxy/feed</code> to get a filtered RSS feed.</p>
<p>Example: <a href="{{.Example}}">{{.Example}}</a></p>
<p>Blocked creators: <strong>{{.Creators}}</strong></p>
{{if .Categories}}<p>Blocked categories: <strong>{{.Categories}}</strong></p>
{{end}}`))

type FilterConfig struct {
	BlockedCreators   []string
	BlockedCategories []string
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleRoot)
	mux.HandleFunc("/proxy/feed", handleProxyFeed)

	serve(mux)
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	cfg := configFromRequest(r)
	example := url.URL{
		Path:     "/proxy/feed",
		RawQuery: url.Values{"url": {cfg.FeedURL}}.Encode(),
	}
	data := struct{ Example, Creators, Categories string }{
		Example:    example.String(),
		Creators:   strings.Join(cfg.Filter.BlockedCreators, ", "),
		Categories: strings.Join(cfg.Filter.BlockedCategories, ", "),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := rootPage.Execute(w, data); err != nil {
		log.Printf("render root page: %v", err)
	}
}

func handleProxyFeed(w http.ResponseWriter, r *http.Request) {
	cfg := configFromRequest(r)
	if err := validateFeedURL(cfg.FeedURL); err != nil {
		http.Error(w, "Invalid feed URL", http.StatusBadRequest)
		return
	}

	xmlBytes, status, err := fetch(r.Context(), cfg.FeedURL)
	if errors.Is(err, errFeedTooLarge) {
		http.Error(w, "Upstream RSS feed exceeds size limit", http.StatusBadGateway)
		return
	}
	if err != nil {
		log.Printf("fetch error url=%s: %v", cfg.FeedURL, err)
		http.Error(w, "Error fetching RSS feed", http.StatusBadGateway)
		return
	}
	if status < 200 || status >= 300 {
		log.Printf("fetch non-2xx url=%s status=%d", cfg.FeedURL, status)
		http.Error(w, "Upstream returned non-2xx", http.StatusBadGateway)
		return
	}

	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(xmlBytes); err != nil {
		log.Printf("xml parse error url=%s: %v", cfg.FeedURL, err)
		http.Error(w, "Error parsing RSS feed XML", http.StatusBadGateway)
		return
	}

	removed := filter(doc, cfg.Filter)

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("X-Removed-Items", fmt.Sprintf("%d", removed))

	out, err := doc.WriteToBytes()
	if err != nil {
		log.Printf("xml serialize error url=%s: %v", cfg.FeedURL, err)
		http.Error(w, "Error serializing RSS feed XML", http.StatusInternalServerError)
		return
	}

	_, _ = w.Write(out)
}

func fetch(ctx context.Context, feedURL string) ([]byte, int, error) {
	client := newHTTPClient()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		return validateFeedURL(req.URL.String())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, 0, err
	}

	req.Header.Set("User-Agent", "rssproxy/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, nil
	}
	if resp.ContentLength > maxFeedBytes {
		return nil, resp.StatusCode, errFeedTooLarge
	}
	b, err := readFeedBody(resp.Body, maxFeedBytes)
	return b, resp.StatusCode, err
}

func readFeedBody(body io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, errFeedTooLarge
	}
	return b, nil
}

func validateFeedURL(raw string) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("feed URL must be an HTTP(S) URL without credentials")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !isPublicIP(net.IPAddr{IP: net.ParseIP(ip.String())}) {
		return fmt.Errorf("feed URL must not target a non-public IP address")
	}
	return nil
}

func isPublicIP(addr net.IPAddr) bool {
	ip, ok := netip.AddrFromSlice(addr.IP)
	if !ok {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	blocked := []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"),
	}
	for _, prefix := range blocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

type RequestConfig struct {
	FeedURL string
	Filter  FilterConfig
}

func configFromRequest(r *http.Request) RequestConfig {
	feedURL := r.URL.Query().Get("url")
	if feedURL == "" {
		feedURL = strings.TrimSpace(os.Getenv("FEED_URL_DEFAULT"))
	}
	if feedURL == "" {
		feedURL = fallbackFeedURL
	}

	blockedCreators := queryOrEnvList(r, "blocked_creators", "BLOCKED_CREATORS", fallbackBlockedCreators)
	blockedCategories := queryOrEnvList(r, "blocked_categories", "BLOCKED_CATEGORIES", "")

	return RequestConfig{
		FeedURL: feedURL,
		Filter: FilterConfig{
			BlockedCreators:   blockedCreators,
			BlockedCategories: blockedCategories,
		},
	}
}

func queryOrEnvList(r *http.Request, queryKey string, envKey string, fallback string) []string {
	if raw := strings.TrimSpace(r.URL.Query().Get(queryKey)); raw != "" {
		return splitCSV(raw)
	}
	if raw := strings.TrimSpace(os.Getenv(envKey)); raw != "" {
		return splitCSV(raw)
	}
	if strings.TrimSpace(fallback) == "" {
		return nil
	}
	return splitCSV(fallback)
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

func filter(doc *etree.Document, cfg FilterConfig) int {
	removed := 0
	items := doc.FindElements("//item")
	for _, item := range items {
		if !shouldRemoveItem(item, cfg) {
			continue
		}
		parent := item.Parent()
		if parent == nil {
			continue
		}
		parent.RemoveChild(item)
		removed++
	}
	return removed
}

func shouldRemoveItem(item *etree.Element, cfg FilterConfig) bool {
	if len(cfg.BlockedCreators) > 0 {
		creator := item.FindElement("dc:creator")
		if creator != nil {
			creatorText := strings.TrimSpace(creator.Text())
			for _, blocked := range cfg.BlockedCreators {
				if creatorText == blocked {
					return true
				}
			}
		}
	}

	if len(cfg.BlockedCategories) > 0 {
		cats := item.FindElements("category")
		for _, c := range cats {
			catText := strings.TrimSpace(c.Text())
			for _, blocked := range cfg.BlockedCategories {
				if catText == blocked {
					return true
				}
			}
		}
	}

	return false
}
