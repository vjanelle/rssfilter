package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRootRendersEncodedFeedLink(t *testing.T) {
	query := url.Values{
		"url":                {"https://example.com/feed?one=1&two=2"},
		"blocked_creators":   {"Books & Coffee"},
		"blocked_categories": {"News & Reviews"},
	}
	request := httptest.NewRequest(http.MethodGet, "/?"+query.Encode(), nil)
	response := httptest.NewRecorder()
	handleRoot(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	want := `href="/proxy/feed?url=` + url.QueryEscape(query.Get("url")) + `"`
	for _, text := range []string{want, "Books &amp; Coffee", "News &amp; Reviews"} {
		if !strings.Contains(response.Body.String(), text) {
			t.Errorf("response does not contain %q: %s", text, response.Body.String())
		}
	}
}

func TestReadFeedBodyLimit(t *testing.T) {
	const maxBytes = 4
	for _, input := range []string{"", "rss", "feed"} {
		got, err := readFeedBody(strings.NewReader(input), maxBytes)
		if err != nil || string(got) != input {
			t.Errorf("readFeedBody(%q) = %q, %v", input, got, err)
		}
	}

	body := strings.NewReader("feed data")
	got, err := readFeedBody(body, maxBytes)
	if got != nil || !errors.Is(err, errFeedTooLarge) {
		t.Errorf("oversized body = %q, %v; want nil and size error", got, err)
	}
	if remaining := body.Len(); remaining != len("feed data")-maxBytes-1 {
		t.Errorf("read beyond limit probe: %d bytes remain", remaining)
	}
}
