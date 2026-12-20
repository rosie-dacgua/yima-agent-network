package device

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
)

const maxBody = 128 << 10

var headers = []string{"Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version"}

func proof(endpoint, nonce string, r *http.Request, body []byte) []byte {
	fields := []string{"yima-device-v1", endpoint, nonce, r.Method}
	for _, h := range headers {
		fields = append(fields, r.Header.Get(h))
	}
	sum := sha256.Sum256(body)
	fields = append(fields, raw.EncodeToString(sum[:]))
	b, _ := json.Marshal(fields)
	return b
}

type Signer struct {
	Client   *http.Client
	Endpoint string
	Key      ed25519.PrivateKey
}

func (s *Signer) RoundTrip(r *http.Request) (*http.Response, error) {
	var b []byte
	if r.Body != nil {
		defer r.Body.Close()
		var err error
		b, err = io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil || len(b) > maxBody {
			return nil, netguard.Denied
		}
	}
	if r.URL.String() != s.Endpoint || r.Host != r.URL.Host || len(s.Key) != ed25519.PrivateKeySize || (r.Method != "POST" && r.Method != "DELETE") {
		return nil, netguard.Denied
	}
	challenge, err := http.NewRequestWithContext(r.Context(), "GET", s.Endpoint, nil)
	if err != nil {
		return nil, err
	}
	// Retry only a timed-out challenge, never replay a signed write.
	resp, err := s.Client.Do(challenge)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() && r.Context().Err() == nil {
		resp, err = s.Client.Do(challenge.Clone(r.Context()))
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	nonce := resp.Header.Get("Yima-Challenge")
	if resp.StatusCode != 204 || len(nonce) != 32 {
		return nil, netguard.Denied
	}
	q, err := http.NewRequestWithContext(r.Context(), r.Method, s.Endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	for _, k := range headers {
		if v := r.Header.Get(k); v != "" {
			q.Header.Set(k, v)
		}
	}
	q.Header.Set("Yima-Challenge", nonce)
	q.Header.Set("Yima-Proof", raw.EncodeToString(ed25519.Sign(s.Key, proof(s.Endpoint, nonce, q, b))))
	return s.Client.Do(q)
}

type Gate struct {
	team                        bool
	dir, endpoint, host, bearer string
	bridge                      http.Handler
	mu                          sync.Mutex
	pending                     map[string]time.Time
	now                         func() time.Time
	slots                       chan struct{}
}

func NewGate(dir, endpoint, bearer string, bridge http.Handler) *Gate {
	u, _ := url.Parse(endpoint)
	return &Gate{dir: dir, endpoint: endpoint, host: u.Host, bearer: bearer, bridge: bridge, pending: make(map[string]time.Time), now: time.Now, slots: make(chan struct{}, 8)}
}
func NewTeamGate(dir, endpoint, bearer string, bridge http.Handler) *Gate {
	g := NewGate(dir, endpoint, bearer, bridge)
	g.team = true
	return g
}
func (g *Gate) challenge(now time.Time) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, t := range g.pending {
		if !now.Before(t) {
			delete(g.pending, k)
		}
	}
	if len(g.pending) >= 256 {
		return ""
	}
	var buf [24]byte
	rand.Read(buf[:])
	nonce := raw.EncodeToString(buf[:])
	g.pending[nonce] = now.Add(30 * time.Second)
	return nonce
}
func (g *Gate) consume(nonce string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.pending[nonce]
	delete(g.pending, nonce)
	return ok && now.Before(t)
}
func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.TLS == nil || r.Host != g.host || r.RequestURI != "/device/mcp" || len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("Authorization")) != 0 || len(r.Trailer) > 0 {
		w.WriteHeader(403)
		return
	}
	select {
	case g.slots <- struct{}{}:
		defer func() { <-g.slots }()
	default:
		w.WriteHeader(429)
		return
	}
	if r.Method == "GET" {
		nonce := g.challenge(g.now())
		if nonce == "" {
			w.WriteHeader(429)
			return
		}
		w.Header().Set("Yima-Challenge", nonce)
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" && r.Method != "DELETE" {
		w.WriteHeader(405)
		return
	}
	for _, k := range []string{"Yima-Proof", "Yima-Challenge", "Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version"} {
		if len(r.Header.Values(k)) > 1 {
			w.WriteHeader(400)
			return
		}
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if e != nil || r.Method == "DELETE" && len(b) != 0 {
		w.WriteHeader(400)
		return
	}
	now := g.now()
	nonce := r.Header.Get("Yima-Challenge")
	sig, e := raw.DecodeString(r.Header.Get("Yima-Proof"))
	pub, err := readGrant(g.dir, g.endpoint, now, g.team)
	if e != nil || err != nil || !ed25519.Verify(pub, proof(g.endpoint, nonce, r, b), sig) || !g.consume(nonce, now) {
		w.WriteHeader(401)
		return
	}
	// Construct a clean internal request. No caller-supplied identity reaches MCP.
	q, _ := http.NewRequestWithContext(r.Context(), r.Method, "http://localhost/mcp", bytes.NewReader(b))
	q.RequestURI = "/mcp"
	for _, h := range headers {
		if v := r.Header.Get(h); v != "" {
			q.Header.Set(h, v)
		}
	}
	q.Header.Set("Authorization", "Bearer "+g.bearer)
	g.bridge.ServeHTTP(w, q)
}
