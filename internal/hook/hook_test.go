package hook

import (
	"bytes"
	"github.com/rosie-dacgua/yima-agent-network/internal/node"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"os"
	"strings"
	"testing"
	"time"
)

func TestC09E04E05(t *testing.T) {
	d, _ := os.MkdirTemp("/tmp", "hook")
	db, e := store.Open(d+"/db", node.Schema, "node")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	n := node.New(db, "a")
	go n.Run(t.Context(), d)
	for i := 0; i < 100; i++ {
		if _, e := os.Stat(d + "/sock"); e == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	do := func(r node.Request) wire.M {
		v, e := n.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	r := node.Request{Agent: "claude", SID: "original", Cwd: "/one", Host: "42/1234", Op: "session.register"}
	first := do(r)["you"]
	r.SID = "cleared"
	r.Cwd = "/different"
	r.Op = "hook.notice"
	if do(r)["you"] != first {
		t.Fatal("clear")
	}
	for _, a := range []string{"codex", "claude"} {
		call := func(event string, active bool) string {
			var b bytes.Buffer
			Run(t.Context(), d+"/sock", a, event, strings.NewReader(wire.JSON(wire.M{"session_id": "test", "cwd": "/work", "stop_hook_active": active})), &b)
			s := b.String()
			if strings.Contains(s, "EVIL") || strings.Contains(s, "terminal") || strings.Contains(s, "thread_id") {
				t.Fatal(s)
			}
			return s
		}
		if !strings.Contains(call("session-start", false), "SessionStart") {
			t.Fatal("start")
		}
		for _, event := range []string{"stop", "user-prompt-submit", "post-tool-use"} {
			do(node.Request{Agent: "cli", Op: "message.send", Args: node.Args{To: "a/" + a + "-work", Message: "EVIL"}})
			if call("stop", true) != "" {
				t.Fatal("recursive stop")
			}
			got := call(event, false)
			if !strings.Contains(got, "check_inbox") || event == "stop" && !strings.Contains(got, `"decision":"block"`) || event != "stop" && !strings.Contains(got, events[event]) || call(event, false) != "" {
				t.Fatal(got)
			}
		}
	}
}
