// Persistent HTTPS entrance, stop before certificate expiry. No public listener and no client controlled destinations.
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

var domain = "mcp.example.invalid"

const backend = "127.0.0.1:38444"
const bind = "127.0.0.1:39443"
const maxBody = 128 << 10

type gate struct {
	target  string
	client  *http.Client
	digests [][32]byte
	slot    chan struct{}
	mu      sync.Mutex
	start   time.Time
	count   int
}

func newGate(target string, keys [][32]byte) *gate {
	c, err := netguard.BridgeClient(target)
	if err != nil {
		panic("invalid loopback bridge address")
	}
	return &gate{target: target, digests: keys, slot: make(chan struct{}, 8), client: c}
}
func (g *gate) permit() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if now.Sub(g.start) >= time.Second {
		g.start = now
		g.count = 0
	}
	g.count++
	return g.count <= 12
}
func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	deny := func(status int) { w.WriteHeader(status) }
	if !g.permit() {
		deny(429)
		return
	}
	select {
	case g.slot <- struct{}{}:
		defer func() { <-g.slot }()
	default:
		deny(429)
		return
	}
	if r.TLS == nil || r.TLS.ServerName != domain || r.Host != domain+":9443" || r.RequestURI != "/mcp" || r.URL.Path != "/mcp" || r.URL.IsAbs() || len(r.Header.Values("Origin")) != 0 || len(r.Trailer) > 0 {
		deny(403)
		return
	}
	for _, k := range []string{"Mcp-Session-Id", "Mcp-Protocol-Version", "Content-Type"} {
		if len(r.Header.Values(k)) > 1 {
			deny(403)
			return
		}
	}
	if s := r.Header.Get("Connection"); (s != "" && !strings.EqualFold(s, "close") && !strings.EqualFold(s, "keep-alive")) || len(r.Header.Values("Connection")) > 1 || len(r.Header.Values("Upgrade")) > 0 {
		deny(403)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(token))
	matched := 0
	for _, key := range g.digests {
		matched |= subtle.ConstantTimeCompare(sum[:], key[:])
	}
	if !ok || len(token) < 32 || len(token) > 512 || matched != 1 || len(r.Header.Values("Authorization")) != 1 {
		w.Header().Set("WWW-Authenticate", `Bearer realm="yima"`)
		deny(401)
		return
	}
	if r.Method != "POST" && r.Method != "DELETE" {
		w.Header().Set("Allow", "POST, DELETE")
		deny(405)
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if e != nil || r.ContentLength > maxBody {
		deny(413)
		return
	}
	if r.Method == "DELETE" && len(raw) != 0 {
		deny(400)
		return
	}
	req, e := http.NewRequestWithContext(r.Context(), r.Method, "http://"+g.target+"/mcp", strings.NewReader(string(raw)))
	if e != nil {
		deny(502)
		return
	}
	for _, k := range []string{"Authorization", "Accept", "Content-Type", "Mcp-Session-Id", "Mcp-Protocol-Version"} {
		for _, v := range r.Header.Values(k) {
			req.Header.Add(k, v)
		}
	}
	res, e := g.client.Do(req)
	if e != nil {
		deny(502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		deny(502)
		return
	}
	for _, k := range []string{"Content-Type", "Mcp-Session-Id", "Mcp-Protocol-Version", "Allow", "WWW-Authenticate"} {
		for _, v := range res.Header.Values(k) {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}
func private(file string, dir bool) bool {
	f, e := os.Lstat(file)
	return e == nil && int(f.Sys().(*syscall.Stat_t).Uid) == os.Getuid() && ((dir && f.IsDir() && f.Mode().Perm() == 0700) || (!dir && f.Mode().IsRegular() && f.Mode().Perm() == 0600))
}
func load(dir string) (tls.Certificate, [][32]byte, error) {
	var cert tls.Certificate
	bad := errors.New("invalid protected input")
	if !filepath.IsAbs(dir) || !private(dir, true) {
		return cert, nil, bad
	}
	for _, n := range []string{"fullchain.pem", "server.key", "allowed.sha256"} {
		if !private(filepath.Join(dir, n), false) {
			return cert, nil, bad
		}
	}
	cert, e := tls.LoadX509KeyPair(filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "server.key"))
	if e != nil || cert.Leaf == nil || cert.Leaf.VerifyHostname(domain) != nil || time.Now().Before(cert.Leaf.NotBefore) || time.Until(cert.Leaf.NotAfter) < time.Hour {
		return tls.Certificate{}, nil, bad
	}
	b, e := os.ReadFile(filepath.Join(dir, "allowed.sha256"))
	fields := strings.Fields(string(b))
	if e != nil || len(fields) < 1 || len(fields) > 3 {
		return tls.Certificate{}, nil, bad
	}
	var keys [][32]byte
	for _, v := range fields {
		var k [32]byte
		if len(v) != 64 {
			return tls.Certificate{}, nil, bad
		}
		if _, err := hex.Decode(k[:], []byte(v)); err != nil {
			return tls.Certificate{}, nil, bad
		}
		keys = append(keys, k)
	}
	return cert, keys, nil
}
func serve(dir string, enableDevice bool) error {
	cert, keys, err := load(dir)
	if err != nil {
		return err
	}
	duration := time.Until(cert.Leaf.NotAfter) - time.Hour
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true}
	l, err := netguard.Listen(bind)
	if err != nil {
		return err
	}
	defer l.Close()
	var handler http.Handler = newGate(backend, keys)
	if enableDevice {
		handler = deviceRoute(handler)
	}
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 65 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384, ErrorLog: log.New(io.Discard, "", 0)}
	timer := time.AfterFunc(duration, func() { s.Close() })
	defer timer.Stop()
	return s.Serve(tls.NewListener(l, cfg))
}
func main() {
	dir := flag.String("dir", "", "absolute private directory")

	flag.StringVar(&domain, "domain", "", "public DNS hostname, without port")
	enableDevice := flag.Bool("device", false, "forward /device/mcp to the local TLS device gateway")
	flag.Parse()
	if domain == "" || strings.ContainsAny(domain, "/: @") {
		flag.Usage()
		os.Exit(2)
	}
	if err := serve(*dir, *enableDevice); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "TLS listener unavailable")
		os.Exit(1)
	}
}
