package e2e

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
)

func TestPairBridge(t *testing.T) {
	bridge := os.Getenv("YIMA_BRIDGE")
	if bridge == "" || os.Getenv("YIMA_EXE") == "" {
		t.Skip("build fresh YIMA_EXE and YIMA_BRIDGE first")
	}
	root, e := os.MkdirTemp(testRoot(), "gm")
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
	hub := free()
	h := root + "/h"
	hp := run(t, h, "hub", "init", "--listen", hub)
	names := []string{"grok", "muse", "third"}
	for _, n := range names {
		pin := run(t, root+"/"+n, "node", "init", "--name", n+"-gw")
		run(t, h, "hub", "node", "add", "--name", n+"-gw", "--fingerprint", pin)
		run(t, root+"/"+n, "node", "pair", "--hub", hub, "--fingerprint", hp)
	}
	start(t, h, "hub")
	for _, n := range names {
		d := root + "/" + n
		start(t, d, "node")
		until(t, 8*time.Second, func() bool {
			b, e := cmd(d, "doctor", "--json").Output()
			return e == nil && strings.Contains(string(b), `"online"`)
		})
	}
	tokens := []string{rand.Text() + rand.Text(), rand.Text() + rand.Text()}
	digest := func(i int) string { return fmt.Sprintf("%x\n", sha256.Sum256([]byte(tokens[i]))) }
	file := root + "/bearer.sha256"
	if e = os.WriteFile(file, []byte(digest(0)+digest(1)), 0600); e != nil {
		t.Fatal(e)
	}
	addr := free()
	proc := exec.Command(bridge, "-root", root, "-listen", addr)
	if e = proc.Start(); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { kill(proc) })
	hc := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 10 * time.Second}
	defer hc.CloseIdleConnections()
	sessions := [2]string{}
	post := func(token, sid, method string, params M) (int, string, []byte) {
		t.Helper()
		req := M{"jsonrpc": "2.0", "method": method, "params": params}
		if method != "notifications/initialized" {
			req["id"] = 1
		}
		r, e := http.NewRequest("POST", "http://"+addr+"/mcp", strings.NewReader(wire.JSON(req)))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if sid != "" {
			r.Header.Set("Mcp-Session-Id", sid)
			r.Header.Set("Mcp-Protocol-Version", "2025-06-18")
		}
		resp, e := hc.Do(r)
		if e != nil {
			return 0, "", nil
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(resp.Body)
		if e != nil {
			t.Fatal(e)
		}
		for _, secret := range []string{tokens[0], tokens[1], "yima/lease", "lease_id", "third-gw", "private-test"} {
			if strings.Contains(string(b), secret) {
				t.Fatal("leaked private data")
			}
		}
		return resp.StatusCode, resp.Header.Get("Mcp-Session-Id"), b
	}
	init := M{"protocolVersion": "2025-06-18", "capabilities": M{}, "clientInfo": M{"name": "mock", "version": "1"}}
	until(t, 5*time.Second, func() bool { code, _, _ := post("", "", "initialize", init); return code == 401 })
	if code, _, _ := post(rand.Text()+rand.Text(), "", "initialize", init); code != 401 {
		t.Fatal("wrong credential", code)
	}
	for i, key := range tokens {
		code, sid, b := post(key, "", "initialize", init)
		if code != 200 || sid == "" || !strings.Contains(string(b), "2025-06-18") {
			t.Fatal("init", code, string(b))
		}
		sessions[i] = sid
		if code, _, _ := post(key, sid, "notifications/initialized", M{}); code != 202 {
			t.Fatal("notify", code)
		}
		if code, _, b := post(key, sid, "tools/list", M{}); code != 200 || strings.Count(string(b), `"inputSchema"`) != 4 {
			t.Fatal("tools", code)
		}
	}
	if sessions[0] == sessions[1] {
		t.Fatal("shared session")
	}
	for i, key := range tokens {
		if code, _, _ := post(key, sessions[1-i], "tools/list", M{}); code != 404 {
			t.Fatal("cross identity", code)
		}
		if code, _, _ := post("", sessions[i], "tools/list", M{}); code != 401 {
			t.Fatal("session without token", code)
		}
	}
	tool := func(i int, name string, args M) M {
		t.Helper()
		code, _, b := post(tokens[i], sessions[i], "tools/call", M{"name": name, "arguments": args, "_meta": M{"sessionId": "spoof", "threadId": "overridden"}})
		var reply struct {
			Result struct{ Content []struct{ Text string } }
		}
		var v M
		if code != 200 || json.Unmarshal(b, &reply) != nil || len(reply.Result.Content) != 1 || json.Unmarshal([]byte(reply.Result.Content[0].Text), &v) != nil {
			t.Fatal(name, code, string(b))
		}
		return v
	}
	addresses := []string{"grok-gw/grok", "muse-gw/muse"}
	for i, self := range addresses {
		until(t, 8*time.Second, func() bool {
			v := tool(i, "list_peers", M{})
			return v["you"] == self && len(v["peers"].([]any)) == 1 && v["peers"].([]any)[0].(M)["address"] == addresses[1-i]
		})
		if tool(i, "send_message", M{"to": "third-gw/terminal", "message": "forbidden"})["error"] == nil {
			t.Fatal("escaped pair")
		}
	}
	other := root + "/third"
	var foreign M
	if json.Unmarshal([]byte(run(t, other, "send", "--to", addresses[0], "private-test")), &foreign) != nil {
		t.Fatal("third send")
	}
	fid := foreign["id"].(string)
	until(t, 8*time.Second, func() bool { return strings.Contains(run(t, other, "status", fid), "delivered") })
	if tool(0, "send_message", M{"reply_to": fid, "message": "forbidden"})["error"] == nil {
		t.Fatal("foreign reply")
	}
	if len(tool(0, "check_inbox", M{})["messages"].([]any)) != 0 {
		t.Fatal("foreign inbox")
	}
	stage := func(i int, id, want string) {
		until(t, 8*time.Second, func() bool {
			v := tool(i, "message_status", M{"ids": []string{id}})
			return v["messages"].([]any)[0].(M)["stage"] == want
		})
	}
	receive := func(i int, id, body, thread string, reply any) {
		t.Helper()
		v := tool(i, "check_inbox", M{"wait_secs": 5})
		list := v["messages"].([]any)
		if len(list) != 1 || v["you"] != addresses[i] {
			t.Fatal(v)
		}
		m := list[0].(M)
		if m["from"] != addresses[1-i] || m["id"] != id || m["thread_id"] != thread || m["reply_to"] != reply || m["body"] != body || m["redelivered"] != false {
			t.Fatal(m)
		}
	}
	for i := range tokens {
		j := 1 - i
		id := tool(i, "send_message", M{"to": addresses[j], "message": "信件"})["id"].(string)
		if tool(j, "message_status", M{"ids": []string{id}})["error"] == nil {
			t.Fatal("foreign outbox")
		}
		stage(i, id, "delivered")
		receive(j, id, "信件", id, nil)
		stage(i, id, "handed")
		rid := tool(j, "send_message", M{"reply_to": id, "message": "回复"})["id"].(string)
		receive(i, rid, "回复", id, id)
		stage(i, id, "replied")
		stage(j, rid, "handed")
		t.Log("paired", addresses[i], id, rid)
	}
	for i := range tokens {
		if len(tool(i, "check_inbox", M{})["messages"].([]any)) != 0 {
			t.Fatal("duplicate")
		}
	}
	db, e := sql.Open("sqlite", "file:"+h+"/hub/db?mode=ro")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var all, replied, handed, untouched int
	if e = db.QueryRow("select count(*),sum(stage='replied'),sum(stage='handed'),sum(sender='third-gw' and stage='delivered') from messages").Scan(&all, &replied, &handed, &untouched); e != nil || all != 5 || replied != 2 || handed != 2 || untouched != 1 {
		t.Fatal(e, all, replied, handed, untouched)
	}
}
