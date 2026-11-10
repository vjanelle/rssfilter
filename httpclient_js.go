//go:build js && wasm

package main

import (
	"net/http"
	"time"

	workersfetch "github.com/syumai/workers-go/cloudflare/fetch"
)

func newHTTPClient() *http.Client {
	client := workersfetch.NewClient().HTTPClient(workersfetch.RedirectModeManual)
	client.Timeout = 15 * time.Second
	return client
}
