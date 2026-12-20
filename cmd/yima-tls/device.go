package main

import (
	"bytes"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"io"
	"net/http"
)

func deviceRoute(original http.Handler) http.Handler {
	client := netguard.DeviceLoopback(domain)
	slots := make(chan struct{}, 4)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/device/mcp" {
			original.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.TLS == nil || r.TLS.ServerName != domain || r.Host != domain || r.RequestURI != "/device/mcp" || r.URL.IsAbs() || len(r.Header.Values("Authorization")) > 0 || len(r.Header.Values("Origin")) > 0 || len(r.Trailer) > 0 || len(r.Header.Values("Upgrade")) > 0 {
			w.WriteHeader(403)
			return
		}
		if r.Method != "GET" && r.Method != "POST" && r.Method != "DELETE" {
			w.WriteHeader(405)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(429)
			return
		}
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if e != nil || r.Method != "POST" && len(b) > 0 {
			w.WriteHeader(400)
			return
		}
		q, e := http.NewRequestWithContext(r.Context(), r.Method, "https://127.0.0.1:39445/device/mcp", bytes.NewReader(b))
		if e != nil {
			w.WriteHeader(502)
			return
		}
		q.Host = domain
		for _, k := range []string{"Yima-Challenge", "Yima-Proof", "Mcp-Session-Id", "Mcp-Protocol-Version", "Content-Type", "Accept"} {
			if len(r.Header.Values(k)) > 1 {
				w.WriteHeader(400)
				return
			}
			if v := r.Header.Get(k); v != "" {
				q.Header.Set(k, v)
			}
		}
		res, e := client.Do(q)
		if e != nil {
			w.WriteHeader(502)
			return
		}
		defer res.Body.Close()
		if res.StatusCode >= 300 && res.StatusCode < 400 {
			w.WriteHeader(502)
			return
		}
		for _, k := range []string{"Yima-Challenge", "Mcp-Session-Id", "Mcp-Protocol-Version", "Content-Type", "Allow"} {
			if v := res.Header.Get(k); v != "" {
				w.Header().Set(k, v)
			}
		}
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
	})
}
