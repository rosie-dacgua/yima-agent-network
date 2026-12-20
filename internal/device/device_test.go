package device

import (
	"crypto/ed25519"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeviceGrant(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	url := "https://lab.example/device/mcp"
	code, e := Join(dir, url)
	if e != nil {
		t.Fatal(e)
	}
	key, e := Key(dir, url)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	if _, e = Key(dir, url+"x"); e == nil {
		t.Fatal("changed endpoint")
	}
	if e = Approve(dir, url+"x", code, now); e == nil {
		t.Fatal("wrong target approved")
	}
	if e = Approve(dir, url, code, now.Add(5*time.Minute)); e == nil {
		t.Fatal("stale request")
	}
	if e = Approve(dir, url, code, now); e != nil {
		t.Fatal(e)
	}
	if _, e = active(dir, url, now.Add(15*time.Minute)); e == nil {
		t.Fatal("expired grant")
	}
	if e = os.Chmod(filepath.Join(dir, "device.key"), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = Key(dir, url); e == nil {
		t.Fatal("public key file accepted")
	}
	calls := 0
	g := NewGate(dir, url, "private", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer private" || r.Header.Get("Yima-Proof") != "" || r.URL.Path != "/mcp" {
			t.Error("upstream headers")
		}
		w.WriteHeader(202)
	}))
	g.now = func() time.Time { return now }
	check := func(r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r.RequestURI = r.URL.RequestURI()
		g.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		return w
	}
	challenge := func() string { return check(httptest.NewRequest("GET", url, nil), 204).Header().Get("Yima-Challenge") }
	signed := func(n string) *http.Request {
		r := httptest.NewRequest("POST", url, strings.NewReader("ok"))
		r.Header.Set("Yima-Challenge", n)
		r.Header.Set("Yima-Proof", raw.EncodeToString(ed25519.Sign(key, proof(url, n, r, []byte("ok")))))
		return r
	}
	check(httptest.NewRequest("POST", url, nil), 401)
	n := challenge()
	r := signed(n)
	r.Body = io.NopCloser(strings.NewReader("tampered"))
	check(r, 401)
	r = signed(n)
	r.Header.Set("Mcp-Session-Id", "different")
	check(r, 401)
	check(signed(n), 202)
	check(signed(n), 401)
	n = challenge()
	now = now.Add(31 * time.Second)
	check(signed(n), 401)
	n = challenge()
	now = now.Add(15 * time.Minute)
	check(signed(challenge()), 401)
	now = now.Add(-15 * time.Minute)
	if err := Revoke(dir); err != nil {
		t.Fatal(err)
	}
	check(signed(n), 401)
	if e = Approve(dir, url, code, now); e == nil {
		t.Fatal("reapproved used code")
	}
	if calls != 1 {
		t.Fatal("unexpected upstream request")
	}
}
func TestDeviceEndpoint(t *testing.T) {
	for _, url := range []string{"http://localhost/device/mcp", "https://host/mcp", "https://u:p@host/device/mcp", "https://host/device/mcp?x", "https://host/device/mcp#secret", "https://host/device%2fmcp"} {
		if _, err := netguard.DeviceHTTPS(url, nil); err == nil {
			t.Fatal("accepted", url)
		}
	}
}
