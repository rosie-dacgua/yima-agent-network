package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrivateTLS(t *testing.T) {
	d := t.TempDir()
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.Chmod(d, 0700))
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(e)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{domain}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(2 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	must(e)
	keyBytes, e := x509.MarshalPKCS8PrivateKey(key)
	must(e)
	token := rand.Text() + rand.Text()
	digest := sha256.Sum256([]byte(token))
	must(os.WriteFile(d+"/fullchain.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600))
	must(os.WriteFile(d+"/server.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes}), 0600))
	must(os.WriteFile(d+"/allowed.sha256", []byte(fmt.Sprintf("%x", digest)), 0600))
	pair, keys, e := load(d)
	must(e)
	must(os.Chmod(d+"/server.key", 0644))
	if _, _, e := load(d); e == nil {
		t.Fatal("accepted loose private key")
	}
	must(os.Chmod(d+"/server.key", 0600))
	var hits atomic.Int32
	var dst string
	backendServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Host != dst || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Mcp-Protocol-Version") != "2025-11-25" || r.Header.Get("Mcp-Session-Id") != "request-id" || r.Header.Get("X-Forwarded-For") != "" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Mcp-Session-Id", "response-id")
		w.WriteHeader(200)
	}))
	defer backendServer.Close()
	dst = strings.TrimPrefix(backendServer.URL, "http://")
	gate := newGate(dst, keys)
	srv := httptest.NewUnstartedServer(gate)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(pair.Leaf)
	c := &http.Client{Transport: &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: domain, MinVersion: tls.VersionTLS13}}, Timeout: 5 * time.Second}
	defer c.CloseIdleConnections()
	test := func(path, variant string, want int) {
		body := "{}"
		if variant == "big" {
			body = strings.Repeat("a", maxBody+1)
		}
		r, e := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		must(e)
		r.Host = domain + ":9443"
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Forwarded-For", "untrusted")
		r.Header.Set("Mcp-Protocol-Version", "2025-11-25")
		r.Header.Set("Mcp-Session-Id", "request-id")
		switch variant {
		case "missing":
			r.Header.Del("Authorization")
		case "wrong":
			r.Header.Set("Authorization", "Bearer "+rand.Text()+rand.Text())
		case "duplicate":
			r.Header.Add("Authorization", "Bearer "+token)
		case "host":
			r.Host = "wrong.invalid"
		case "origin":
			r.Header.Set("Origin", "")
		case "get":
			r.Method = "GET"
		case "session":
			r.Header.Add("Mcp-Session-Id", "other")
		}
		res, e := c.Do(r)
		must(e)
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
		if res.StatusCode != want || want == 200 && res.Header.Get("Mcp-Session-Id") != "response-id" {
			t.Fatalf("%s got %d want %d", variant, res.StatusCode, want)
		}
	}
	test("/mcp", "missing", 401)
	test("/mcp", "wrong", 401)
	test("/mcp", "duplicate", 401)
	test("/mcp", "host", 403)
	test("/mcp", "origin", 403)
	test("/mcp", "session", 403)
	test("/mcp?x", "query", 403)
	test("/other", "other", 403)
	test("/mcp", "get", 405)
	test("/mcp", "big", 413)
	test("/mcp", "valid", 200)
	if hits.Load() != 1 {
		t.Fatal("unauthorized request reached upstream")
	}
	gate.mu.Lock()
	gate.start = time.Now()
	gate.count = 12
	gate.mu.Unlock()
	test("/mcp", "quota", 429)
	t.Log("TLS 1.3 private trust, key mode, authorization, host, origin, query, methods, body limit, header isolation, session and rate limit passed")
}

func TestDeviceRouteBoundaries(t *testing.T) {
	h := deviceRoute(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(418) }))
	for _, tc := range []struct {
		route, header string
		status        int
	}{
		{"/mcp", "", 418}, {"/device/mcp", "Authorization", 403}, {"/device/mcp", "Origin", 403}, {"/device/mcp?x=1", "", 403}, {"/device/mcp", "", 405},
	} {
		r := httptest.NewRequest("PUT", tc.route, nil)
		r.Host = domain
		r.TLS = &tls.ConnectionState{ServerName: domain}
		if tc.header != "" {
			r.Header.Set(tc.header, "invalid")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v: got %d", tc, w.Code)
		}
	}
}
