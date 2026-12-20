package netguard

import (
	"crypto/tls"
	"crypto/x509"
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
	c.Timeout = 20 * time.Second
	return c, nil
}

func SignedClient(rt http.RoundTripper) *http.Client {
	return &http.Client{Transport: rt, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
