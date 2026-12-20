package mcpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/node"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type endpoint struct {
	digest  [32]byte
	handler http.Handler
	client  *http.Client
}

// Bridge binds each credential to a separate SDK session table and local
// Node. Neither MCP metadata nor HTTP headers select mailbox or destination.
func Bridge(ctx context.Context, root string, hashes []string) (http.Handler, error) {
	if len(hashes) != 2 || strings.EqualFold(hashes[0], hashes[1]) {
		return nil, errors.New("two distinct SHA-256 digests required")
	}
	return buildBridge(ctx, root, []Member{{Name: "grok", Digest: hashes[0], Peers: []string{"muse"}}, {Name: "muse", Digest: hashes[1], Peers: []string{"grok"}}}, false)
}

func buildBridge(ctx context.Context, root string, members []Member, team bool) (http.Handler, error) {
	ends := make([]endpoint, len(members))
	for i, m := range members {
		d := m.Digest
		if len(d) != 64 {
			return nil, errors.New("invalid digest")
		}
		if _, e := hex.Decode(ends[i].digest[:], []byte(d)); e != nil {
			return nil, errors.New("invalid digest")
		}
	}

	addr := func(n string) string { return n + "-gw/" + n }
	for i, m := range members {
		name := m.Name
		ep := &ends[i]
		scope := &node.PairScope{Self: addr(name)}
		if team {
			for _, peer := range m.Peers {
				scope.Peers = append(scope.Peers, addr(peer))
			}
		} else {
			scope.Peer = addr(m.Peers[0])
		}
		path := filepath.Join(root, name, "node", "sock")
		c := netguard.Local(path)
		ep.client = c
		live := &session{path: path}
		base := node.Request{Agent: "codex", SID: "yima-bridge-" + name, Box: name, Pair: scope}
		register := func() bool {
			r := base
			r.Op = "session.register"
			r.Conn = live.connect(ctx)
			return r.Conn != "" && Call(ctx, c, r)["you"] == scope.Self
		}
		if !register() {
			return nil, errors.New("dedicated node unavailable or identity mismatch")
		}
		srv := scopedServer(team, func(call context.Context, _ mcp.Meta, op string, args node.Args) wire.M {
			fail := wire.M{"error": "request_denied"}
			if op == "message.send" {
				if !team && args.To == "" {
					args.To = scope.Peer
				}
				if (!scope.Allows(args.To) && !(args.To == "" && args.Reply != "")) || (args.Reply != "" && !wire.ValidID(args.Reply)) {
					return fail
				}
			}
			r := base
			r.Op, r.Args, r.Conn = op, args, live.connect(ctx)
			if r.Conn == "" {
				return fail
			}
			v := Call(call, c, r)
			if v["error"] != nil || v["mailbox_notice"] != nil {
				return fail
			}
			if op == "directory" {
				peers := []wire.M{}
				if entries, ok := v["peers"].([]any); ok {
					for _, entry := range entries {
						p, _ := entry.(map[string]any)
						address, _ := p["address"].(string)
						if scope.Allows(address) {
							peers = append(peers, wire.M{"address": address, "online": p["online"]})
						}
					}
				}
				return wire.M{"you": scope.Self, "peers": peers, "hub": v["hub"]}
			}
			return v
		}, "2025-11-25", "2025-06-18")
		ep.handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{JSONResponse: true, SessionTimeout: 10 * time.Minute, MaxRequestBodyBytes: 128 << 10})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/mcp" || r.URL.RawQuery != "" || r.URL.RawPath != "" || len(r.Header.Values("Origin")) > 0 || len(r.Header.Values("Mcp-Session-Id")) > 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		hash := sha256.Sum256([]byte(token))
		var ep *endpoint
		for i := range ends {
			if subtle.ConstantTimeCompare(hash[:], ends[i].digest[:]) == 1 {
				ep = &ends[i]
			}
		}
		if !ok || len(token) < 32 || len(token) > 512 || len(r.Header.Values("Authorization")) != 1 || ep == nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="yima"`)
			http.Error(w, "unauthorized", 401)
			return
		}
		r.Header.Del("Authorization")
		if r.Method != http.MethodPost {
			if r.Method == http.MethodDelete {
				ep.handler.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Allow", "POST, DELETE")
			http.Error(w, "method not allowed", 405)
			return
		}
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
		if e != nil {
			http.Error(w, "request too large", 413)
			return
		}
		var req struct {
			Method string
			ID     json.RawMessage
		}
		if json.Unmarshal(raw, &req) != nil || req.Method == "" ||
			(req.Method == "initialize") != (r.Header.Get("Mcp-Session-Id") == "") ||
			(req.Method == "tools/call" || req.Method == "initialize") && (len(req.ID) == 0 || string(req.ID) == "null") {
			http.Error(w, "invalid request", 400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		out := &postResponse{header: w.Header(), code: 200}
		ep.handler.ServeHTTP(out, r)
		out.deliver(w, ep.client)
	}), nil
}

// Buffer a single JSON response. Never pass the local lease capability to
// the client. A failed write or flush leaves the lease to expire and retry.
type postResponse struct {
	bytes.Buffer
	header http.Header
	code   int
}

func (p *postResponse) Header() http.Header  { return p.header }
func (p *postResponse) WriteHeader(code int) { p.code = code }
func (p *postResponse) Flush()               {}
func (p *postResponse) deliver(w http.ResponseWriter, c *http.Client) {
	b := p.Bytes()
	var lease string
	if p.code == 200 {
		var msg map[string]json.RawMessage
		var result map[string]json.RawMessage
		var meta struct {
			Lease string `json:"yima/lease"`
		}
		if json.Unmarshal(b, &msg) != nil {
			http.Error(w, "invalid response", 502)
			return
		}
		if json.Unmarshal(msg["result"], &result) == nil && json.Unmarshal(result["_meta"], &meta) == nil && meta.Lease != "" {
			lease = meta.Lease
			delete(result, "_meta")
			msg["result"], _ = json.Marshal(result)
			b, _ = json.Marshal(msg)
		}
	}
	w.Header().Del("Content-Length")
	w.WriteHeader(p.code)
	if len(b) == 0 {
		return
	}
	if n, err := w.Write(b); err != nil || n != len(b) || lease == "" || http.NewResponseController(w).Flush() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	Call(ctx, c, node.Request{Op: "inbox.confirm", Lease: lease})
}
