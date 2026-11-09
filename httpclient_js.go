//go:build js && wasm

package main

import (
	"net/http"
	"time"

	"github.com/syumai/workers-go/cloudflare/fetch"
)

func newHTTPClient() *http.Client {
	client := fetch.NewClient().HTTPClient(fetch.RedirectModeManual)
	client.Timeout = 15 * time.Second
	return client
}
