package mcpserver

import (
	"github.com/rosie-dacgua/yima-agent-network/internal/node"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

type sink struct{ crash bool }

func (s sink) Close() error { return nil }
func (s sink) Write(p []byte) (int, error) {
	if s.crash {
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
	}
	return len(p), nil
}
func TestB07(t *testing.T) {
	d := os.Getenv("LEASE_TEST")
	child := d != ""
	if !child {
		d, _ = os.MkdirTemp("/tmp", "lease")
		c := exec.Command(os.Args[0], "-test.run=^TestB07$")
		c.Env = append(os.Environ(), "LEASE_TEST="+d)
		b, e := c.CombinedOutput()
		if e == nil || c.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
			t.Fatal(e, string(b))
		}
	}
	db, e := store.Open(d+"/db", node.Schema, "node")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	n := node.New(db, "a")
	now := int64(100)
	n.Now = func() int64 { return now }
	call := func(r node.Request) wire.M {
		r.Agent = "cli"
		v, e := n.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if child {
		call(node.Request{Op: "message.send", Args: node.Args{To: "a/terminal", Message: "body"}})
	} else {
		if call(node.Request{Op: "inbox.lease"})["lease_id"] != nil {
			t.Fatal("early lease")
		}
		now += 31
	}
	v := call(node.Request{Op: "inbox.lease"})
	if v["messages"].([]wire.M)[0]["redelivered"] == child {
		t.Fatal(v)
	}
	var stage string
	db.QueryRow("select stage from inbox").Scan(&stage)
	if stage != "delivered" {
		t.Fatal(stage)
	}
	w := writer{sink{child}, func(l string) { call(node.Request{Op: "inbox.confirm", Lease: l}) }}
	io.WriteString(w, wire.JSON(wire.M{"result": wire.M{"_meta": wire.M{"yima/lease": v["lease_id"]}}})+"\n")
	db.QueryRow("select stage from inbox").Scan(&stage)
	if stage != "handed" {
		t.Fatal(stage)
	}
}

func TestBatchConfirm(t *testing.T) {
	var got string
	w := writer{sink{}, func(id string) { got += id }}
	p := []byte(`[{"result":{"_meta":{"yima/lease":"a"}}},{"error":{}},{"result":{"_meta":{"yima/lease":"b"}}}]`)
	w.Write(p)
	if got != "" {
		t.Fatal("incomplete")
	}
	w.Write(append(p, '\n'))
	if got != "ab" {
		t.Fatal(got)
	}
}
