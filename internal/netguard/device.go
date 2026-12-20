package netguard

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DeviceHTTPS is the only public egress path for the device CLI. Respect
// the host's managed egress proxy, but never redirect signed requests.
func DeviceHTTPS(endpoint string, roots *x509.CertPool) (*http.Client, error) {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "/device/mcp" || u.RawPath != "" || strings.ContainsAny(endpoint, "?#") || u.String() != endpoint {
		return nil, Denied
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots}
	t.MaxResponseHeaderBytes = 16384
	t.DisableCompression = true
	c := client(t)
	t.TLSHandshakeTimeout = 35 * time.Second
	c.Timeout = 45 * time.Second
	return c, nil
}

func SignedClient(rt http.RoundTripper) *http.Client {
	return &http.Client{Transport: rt, Timeout: 140 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// DeviceLoopback authenticates the fixed local HTTPS gateway by its public DNS name.
func DeviceLoopback(domain string) *http.Client {
	return &http.Client{Timeout: 28 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != "127.0.0.1:39445" {
				return nil, Denied
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
		},
		TLSClientConfig:    &tls.Config{ServerName: domain, MinVersion: tls.VersionTLS13},
		DisableCompression: true, MaxResponseHeaderBytes: 16384,
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
