//go:build js && wasm

package main

import (
	"net/http"

	"github.com/syumai/workers-go"
)

func serve(handler http.Handler) {
	workers.Serve(handler)
}
