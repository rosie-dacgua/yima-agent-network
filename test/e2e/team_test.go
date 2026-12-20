package e2e

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"github.com/rosie-dacgua/yima-agent-network/internal/mcpserver"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type credentialTransport struct {
	base  http.RoundTripper
	token string
}

func (c credentialTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+c.token)
	return c.base.RoundTrip(r)
}

func TestTeamBridge(t *testing.T)    { exerciseTeam(t, false) }
func TestFiveEndpoints(t *testing.T) { exerciseTeam(t, true) }
func exerciseTeam(t *testing.T, five bool) {
	bridge, stdio := os.Getenv("YIMA_BRIDGE"), os.Getenv("YIMA_STDIO")
	if bridge == "" || stdio == "" || os.Getenv("YIMA_EXE") == "" {
		t.Skip("set YIMA_EXE YIMA_BRIDGE YIMA_STDIO")
	}
	root, e := os.MkdirTemp(testRoot(), "team")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	free := func() string {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		return l.Addr().String()
	}
	hub, addr := free(), free()
	h := root + "/h"
	hp := run(t, h, "hub", "init", "--listen", hub)
	keys := map[string]string{}
	var members []mcpserver.Member
	names := []string{"alpha", "beta", "gamma"}
	if five {
		names = []string{"desktop-a", "desktop-b", "gemini", "grok", "muse"}
	}
	for _, name := range names {
		d := root + "/" + name
		pin := run(t, d, "node", "init", "--name", name+"-gw")
		run(t, h, "hub", "node", "add", "--name", name+"-gw", "--fingerprint", pin)
		run(t, d, "node", "pair", "--hub", hub, "--fingerprint", hp)
		keys[name] = rand.Text() + rand.Text()
		peers := []string{"beta"}
		if name == "beta" {
			peers = []string{"alpha", "gamma"}
		}
		if five {
			peers = nil
			for _, allowed := range names {
				if allowed != name {
					peers = append(peers, allowed)
				}
			}
		}
		members = append(members, mcpserver.Member{Name: name, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(keys[name]))), Peers: peers})
	}
	hs := start(t, h, "hub")
	nodes := map[string]*exec.Cmd{}
	startNode := func(name string) {
		d := root + "/" + name
		nodes[name] = start(t, d, "node")
		until(t, 10*time.Second, func() bool {
			b, e := cmd(d, "doctor", "--json").Output()
			return e == nil && strings.Contains(string(b), `"online"`)
		})
	}
	for _, m := range members {
		startNode(m.Name)
	}
	endpoint := "http://" + addr + "/mcp"
	target, _ := url.Parse("http://" + addr)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{Proxy: nil}
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = addr; proxy.ServeHTTP(w, r) }))
	t.Cleanup(tls.Close)
	startBridge := func() *exec.Cmd {
		if err := os.WriteFile(root+"/team.json", []byte(wire.JSON(members)), 0600); err != nil {
			t.Fatal(err)
		}
		proc := exec.Command(bridge, "-root", root, "-listen", addr, "-team")
		if e := proc.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if proc.ProcessState == nil {
				kill(proc)
			}
		})
		until(t, 6*time.Second, func() bool {
			c, e := net.DialTimeout("tcp", addr, time.Second)
			if e != nil {
				return false
			}
			c.Close()
			return true
		})
		return proc
	}
	proc := startBridge()
	connect := func(tr mcp.Transport) *mcp.ClientSession {
		t.Logf("connecting %T", tr)
		s, e := mcp.NewClient(&mcp.Implementation{Name: "mock", Version: "1"}, nil).Connect(t.Context(), tr, nil)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	remote := func(name string) *mcp.ClientSession {
		c := &http.Client{Transport: credentialTransport{tls.Client().Transport, keys[name]}, Timeout: 10 * time.Second}
		return connect(&mcp.StreamableClientTransport{Endpoint: tls.URL + "/mcp", HTTPClient: c, DisableStandaloneSSE: true, MaxRetries: -1})
	}
	local := func(name string) *mcp.ClientSession {
		token := root + "/" + name + ".token"
		if err := os.WriteFile(token, []byte(keys[name]), 0600); err != nil {
			t.Fatal(err)
		}
		return connect(&mcp.CommandTransport{Command: exec.Command(stdio, "-url", endpoint, "-token-file", token)})
	}
	tool := func(s *mcp.ClientSession, name string, args M) M {
		return call(t, s, "forged-shared-session", name, args)
	}
	if five {
		clients := map[string]*mcp.ClientSession{}
		for _, name := range names {
			if strings.HasPrefix(name, "local") {
				clients[name] = local(name)
			} else {
				clients[name] = remote(name)
			}
		}
		addrFor := func(n string) string { return n + "-gw/" + n }
		status := func(n, id, stage string) {
			until(t, 8*time.Second, func() bool {
				v := tool(clients[n], "message_status", M{"ids": []string{id}})
				return strings.Contains(wire.JSON(v), `"stage":"`+stage+`"`)
			})
		}
		take := func(recipient, from, id, thread string, reply any) {
			v := tool(clients[recipient], "check_inbox", M{"wait_secs": 5})
			list, ok := v["messages"].([]any)
			if !ok || len(list) != 1 || v["you"] != addrFor(recipient) {
				t.Fatal("inbox mismatch", recipient, v)
			}
			m := list[0].(M)
			if m["id"] != id || m["from"] != addrFor(from) || m["reply_to"] != reply || m["thread_id"] != thread || m["redelivered"] != false {
				t.Fatal("wrong envelope", m)
			}
		}
		for _, from := range names {
			src := clients[from]
			until(t, 10*time.Second, func() bool {
				v := tool(src, "list_team", M{})
				list, ok := v["peers"].([]any)
				if !ok || len(list) != 4 || v["you"] != addrFor(from) {
					return false
				}
				for _, n := range names {
					if n != from && !strings.Contains(wire.JSON(list), addrFor(n)) {
						return false
					}
				}
				return true
			})
			if tool(src, "send_message", M{"to": addrFor(from), "message": "self"})["error"] == nil {
				t.Fatal("self")
			}
			for _, to := range names {
				if to == from {
					continue
				}
				dst := clients[to]
				req := M{"to": addrFor(to), "message": "probe " + from + " " + to, "idempotency_key": from + "-" + to}
				id := tool(src, "send_message", req)["id"].(string)
				if r := tool(src, "send_message", req); r["id"] != id || r["duplicate"] != true {
					t.Fatal("duplicate", r)
				}
				if tool(dst, "message_status", M{"ids": []string{id}})["error"] == nil {
					t.Fatal("outbox leaked")
				}
				status(from, id, "delivered")
				take(to, from, id, id, nil)
				status(from, id, "handed")
				rid := tool(dst, "send_message", M{"message": "ack " + to + " " + from, "reply_to": id})["id"].(string)
				take(from, to, rid, id, id)
				status(from, id, "replied")
				status(to, rid, "handed")
				t.Logf("PASS %s -> %s, dedup, scoped status, handed, linked reply", from, to)
			}
		}
		for _, s := range clients {
			if len(tool(s, "check_inbox", M{})["messages"].([]any)) != 0 {
				t.Fatal("residual mail")
			}
		}
		// Keep an active session across replacement. Revocation must invalidate it.
		sid := clients["muse"].ID()
		kill(proc)
		members = members[:4]
		for i := range members {
			members[i].Peers = members[i].Peers[:3]
		}
		startBridge()
		r, _ := http.NewRequest("POST", tls.URL+"/mcp", strings.NewReader(`{"id":9,"jsonrpc":"2.0","method":"tools/list"}`))
		r.Header.Set("Authorization", "Bearer "+keys["muse"])
		r.Header.Set("Mcp-Session-Id", sid)
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Content-Type", "application/json")
		res, err := tls.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Fatal("revoked session accepted")
		}
		for _, n := range names[:4] {
			var c *mcp.ClientSession
			if strings.HasPrefix(n, "local") {
				c = local(n)
			} else {
				c = remote(n)
			}
			if strings.Contains(wire.JSON(tool(c, "list_team", M{"include_offline": true})), "muse-gw") || tool(c, "send_message", M{"to": addrFor("muse"), "message": "must fail"})["error"] == nil {
				t.Fatal("revoked peer", n)
			}
		}
		t.Log("PASS active token revoked, all four remaining senders deny removed peer")
		return
	}
	alpha, beta, gamma := remote("alpha"), remote("beta"), local("gamma")
	a, b, g := "alpha-gw/alpha", "beta-gw/beta", "gamma-gw/gamma"
	for s, self := range map[*mcp.ClientSession]string{alpha: a, beta: b, gamma: g} {
		result, e := s.ListTools(t.Context(), nil)
		if e != nil || len(result.Tools) != 4 {
			t.Fatal("tools", e)
		}
		until(t, 10*time.Second, func() bool {
			r := tool(s, "list_team", M{})
			list, ok := r["peers"].([]any)
			if !ok || r["you"] != self {
				return false
			}
			if self == b {
				return len(list) == 2 && strings.Contains(wire.JSON(list), a) && strings.Contains(wire.JSON(list), g)
			}
			return len(list) == 1 && list[0].(M)["address"] == b
		})
	}
	t.Log("two HTTPS clients and one stdio client, scoped list_team")
	if tool(alpha, "send_message", M{"message": "no", "to": g})["error"] == nil {
		t.Fatal("ACL")
	}
	if tool(alpha, "send_message", M{"message": "no", "to": b, "files": []M{{"name": "../bad", "text": "x"}}})["error"] == nil {
		t.Fatal("path accepted")
	}
	req := M{"message": "question", "files": []M{{"name": "note.txt", "text": "inline sample"}}, "to": b, "idempotency_key": "once"}
	first := tool(alpha, "send_message", req)
	id := first["id"].(string)
	if r := tool(alpha, "send_message", req); r["id"] != id || r["duplicate"] != true {
		t.Fatal("dedupe", r)
	}
	if tool(gamma, "message_status", M{"ids": []string{id}})["error"] == nil {
		t.Fatal("foreign status")
	}
	receive := func(s *mcp.ClientSession, id, from string) M {
		v := tool(s, "check_inbox", M{"wait_secs": 5})
		list, ok := v["messages"].([]any)
		if !ok || len(list) != 1 {
			t.Fatal("inbox", v)
		}
		m := list[0].(M)
		if m["id"] != id || m["from"] != from {
			t.Fatal(m)
		}
		return m
	}
	if m := receive(beta, id, a); m["body"] != "question" || !strings.Contains(wire.JSON(m["files"]), "inline sample") {
		t.Fatal("missing inline file")
	}
	if tool(beta, "send_message", M{"message": "forward", "reply_to": id, "to": g})["error"] == nil {
		t.Fatal("thread redirected")
	}
	rid := tool(beta, "send_message", M{"reply_to": id, "message": "answer"})["id"].(string)
	if r := receive(alpha, rid, b); r["thread_id"] != id || r["reply_to"] != id {
		t.Fatal("reply", r)
	}
	until(t, 8*time.Second, func() bool {
		return strings.Contains(wire.JSON(tool(alpha, "message_status", M{"ids": []string{id}})), "replied")
	})
	t.Log("dedupe, linked reply, status and ACL denial")
	kill(hs)
	offline := M{"message": "stored", "to": g, "idempotency_key": "reboot"}
	queued := tool(beta, "send_message", offline)
	qid := queued["id"].(string)
	if queued["stage"] != "queued" {
		t.Fatal(queued)
	}
	kill(nodes["beta"])
	start(t, h, "hub")
	startNode("beta")
	until(t, 8*time.Second, func() bool { return tool(beta, "list_team", M{})["you"] == b })
	if r := tool(beta, "send_message", offline); r["id"] != qid || r["duplicate"] != true {
		t.Fatal("lost durable idempotency", r)
	}
	receive(gamma, qid, b)
	if len(tool(gamma, "check_inbox", M{})["messages"].([]any)) != 0 {
		t.Fatal("duplicate delivery")
	}
	back := tool(gamma, "send_message", M{"message": "stdio answer", "reply_to": qid})["id"].(string)
	receive(beta, back, g)
	t.Log("hub outage, sender restart, durable retry, stdio reply")
	oldSID := alpha.ID()
	gamma.Close()
	alpha.Close()
	beta.Close()
	kill(proc)
	members = members[:2]
	members[1].Peers = []string{"alpha"}
	startBridge()
	for _, tc := range []struct {
		name, sid string
		code      int
	}{{"gamma", "", 401}, {"alpha", oldSID, 404}} {
		r, _ := http.NewRequest("POST", tls.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", "Bearer "+keys[tc.name])
		r.Header.Set("Mcp-Session-Id", tc.sid)
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		res, e := tls.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != tc.code {
			t.Fatal("revocation", res.StatusCode)
		}
	}
	beta = remote("beta")
	if tool(beta, "message_status", M{"ids": []string{qid}})["error"] == nil || tool(beta, "send_message", offline)["error"] == nil {
		t.Fatal("revoked edge")
	}
	t.Log("revoked token, old session and historic status denied")
}
