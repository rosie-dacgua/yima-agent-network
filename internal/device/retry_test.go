package device

import (
	"crypto/ed25519"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDeviceRetry(t *testing.T) {
	for _, tc := range []struct {
		name                string
		status, gets, posts int
	}{{"timeout", 204, 2, 1}, {"denied", 401, 1, 0}, {"persistent", 0, 2, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			gets, posts := 0, 0
			url := "https://example.invalid/device/mcp"
			s := Signer{Endpoint: url, Key: ed25519.NewKeyFromSeed(make([]byte, 32)), Client: &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method == "POST" {
					posts++
					return nil, os.ErrDeadlineExceeded
				}
				gets++
				if tc.status == 0 || tc.status == 204 && gets == 1 {
					return nil, os.ErrDeadlineExceeded
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Yima-Challenge": {strings.Repeat("x", 32)}}, Body: io.NopCloser(strings.NewReader(""))}, nil
			})}}
			r, _ := http.NewRequest("POST", url, strings.NewReader("msg"))
			if _, err := s.RoundTrip(r); err == nil || gets != tc.gets || posts != tc.posts {
				t.Fatalf("gets=%d posts=%d err=%v", gets, posts, err)
			}
		})
	}
}

func TestDeviceTeamGrant(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	url := "https://example.invalid/device/mcp"
	code, err := Join(dir, url)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	if err = ApproveTeam(dir, url, code, now); err != nil {
		t.Fatal(err)
	}
	if _, err = active(dir, url, now); err == nil {
		t.Fatal("team grant in test mode")
	}
	if _, err = readGrant(dir, url, now.Add(TeamLifetime-time.Second), true); err != nil {
		t.Fatal(err)
	}
	if _, err = readGrant(dir, url, now.Add(TeamLifetime), true); err == nil {
		t.Fatal("expired")
	}
	if err = Revoke(dir); err != nil {
		t.Fatal(err)
	}
	if _, err = readGrant(dir, url, now, true); err == nil {
		t.Fatal("revoked")
	}
	if err = ApproveTeam(dir, url, code, now); err == nil {
		t.Fatal("reused")
	}
}
