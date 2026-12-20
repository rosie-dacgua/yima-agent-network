package netguard

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TeamClient permits exactly one private IP:port. Only loopback may use HTTP.
// No lookups, proxy discovery, cross-origin redirects or implicit ports.
func TeamClient(raw string) (*http.Client, error) {
	u, err := url.Parse(raw)
	if err != nil || !Allowed(u.Host) || u.User != nil || u.Path != "/mcp" || u.RawPath != "" || strings.ContainsAny(raw, "?#") || !(u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1") {
		return nil, Denied
	}
	c := client(&http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != u.Host || network != "tcp" {
			return nil, Denied
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", u.Host)
	}})
	c.Timeout = 65 * time.Second
	return c, nil
}

// BridgeClient is the TLS gateway's loopback-only HTTP client.
func BridgeClient(addr string) (*http.Client, error) {
	c, err := TeamClient("http://" + addr + "/mcp")
	if err != nil {
		return nil, err
	}
	t := c.Transport.(*http.Transport)
	t.DisableCompression = true
	t.ResponseHeaderTimeout = 59 * time.Second
	t.MaxResponseHeaderBytes = 16384
	c.Timeout = 62 * time.Second
	return c, nil
}
