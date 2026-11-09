//go:build !js || !wasm

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

func newHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: nil, // Do not let environment proxy settings bypass destination checks.
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if !isPublicIP(ip) {
					return nil, fmt.Errorf("feed host resolves to a non-public IP address")
				}
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("feed host has no IP addresses")
			}
			dialer := &net.Dialer{Timeout: 10 * time.Second}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: transport}
}
