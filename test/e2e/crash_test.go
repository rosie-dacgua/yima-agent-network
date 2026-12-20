package e2e

import (
	"database/sql"
	"errors"
	"github.com/rosie-dacgua/yima-agent-network/internal/cli"
	"github.com/rosie-dacgua/yima-agent-network/internal/hub"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/node"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"modernc.org/sqlite"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Only the role under fault injection uses a test executable. The other
// roles use the release binary and continue running across the crash.
func TestB01Separate(t *testing.T) {
	if os.Getenv("YIMA_EXE") == "" {
		t.Skip("use scripts/team-test.sh to build test binaries")
	}
	if target := os.Getenv("YN_CRASH"); target != "" {
		d := os.Getenv("YN_FIXTURE")
		role := "node"
		schema := node.Schema
		if strings.HasPrefix(target, "POST") {
			role = "hub"
			schema = hub.Schema
		}
		d += "/" + role
		lock, e := store.Lock(d)
		if e != nil {
			t.Fatal(e)
		}
		defer lock.Close()
		db, e := store.Open(d+"/db", schema, role)
		if e != nil {
			t.Fatal(e)
		}
		db.Point = func(p string) {
			if p == target {
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
		}
		cfg, e := cli.ConfigAt(d)
		if e != nil {
			t.Fatal(e)
		}
		cert, e := identity.Load(d)
		if e != nil {
			t.Fatal(e)
		}
		if role == "hub" {
			t.Fatal(hub.New(db).Run(t.Context(), cert, cfg.Listen))
		}
		n := node.New(db, cfg.Name)
		n.Client = netguard.Hub(cfg.Hub, cfg.Pin, cert)
		n.URL = "https://" + cfg.Hub
		t.Fatal(n.Run(t.Context(), d))
	}
	for _, label := range []string{"message.send", "POST /v1/messages", "sent", "receive", "POST /v1/acks", "acked"} {
		for _, suffix := range []string{".before", ".after"} {
			target := label + suffix
			t.Run(target, func(t *testing.T) {
				root, _ := os.MkdirTemp(testRoot(), "cut")
				h, a, b := root+"/h", root+"/a", root+"/b"
				l, e := net.Listen("tcp", "127.0.0.1:0")
				if e != nil {
					t.Fatal(e)
				}
				addr := l.Addr().String()
				l.Close()
				hp := run(t, h, "hub", "init", "--listen", addr)
				for name, d := range map[string]string{"a": a, "b": b} {
					pin := run(t, d, "node", "init", "--name", name)
					run(t, h, "hub", "node", "add", "--name", name, "--fingerprint", pin)
					run(t, d, "node", "pair", "--hub", addr, "--fingerprint", hp)
				}
				victim := a
				if strings.HasPrefix(label, "POST") {
					victim = h
				} else if label == "receive" || label == "acked" {
					victim = b
				}
				c := exec.Command(os.Args[0], "-test.run=^TestB01Separate$")
				c.Env = append(os.Environ(), "YN_CRASH="+target, "YN_FIXTURE="+victim)
				if e = c.Start(); e != nil {
					t.Fatal(e)
				}
				defer c.Process.Kill()
				for d, role := range map[string]string{a: "node", b: "node", h: "hub"} {
					if d != victim {
						start(t, d, role)
					}
				}
				until(t, 6*time.Second, func() bool { return cmd(a, "doctor").Run() == nil })
				send := func() ([]byte, error) {
					return cmd(a, "send", "--to", "b/terminal", "--idempotency-key", "stable", "proof").Output()
				}
				out, e := send()
				if label != "message.send" && (e != nil || !strings.Contains(string(out), "queued")) {
					t.Fatal(e, string(out))
				}
				done := make(chan error, 1)
				go func() { done <- c.Wait() }()
				select {
				case <-time.After(10 * time.Second):
					t.Fatal("missed point")
				case <-done:
					if c.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
						t.Fatal(c.ProcessState)
					}
				}
				role := "node"
				if victim == h {
					role = "hub"
				}
				start(t, victim, role)
				if label == "message.send" {
					until(t, 6*time.Second, func() bool { _, e := send(); return e == nil })
				}
				count := func(p, q string) int {
					t.Helper()
					db, e := sql.Open("sqlite", "file:"+p+"?mode=ro")
					if e != nil {
						t.Fatal(e)
					}
					defer db.Close()
					// WAL recovery can briefly return SQLITE_BUSY_RECOVERY on a read.
					// Retry only busy reads. A successful count of zero or two must still fail.
					deadline := time.Now().Add(2 * time.Second)
					for {
						var n int
						err := db.QueryRow("select count(*) from " + q).Scan(&n)
						if err == nil {
							return n
						}
						var se *sqlite.Error
						if !errors.As(err, &se) || se.Code()&255 != 5 || time.Now().After(deadline) {
							t.Fatalf("read %s: %v", q, err)
						}
						time.Sleep(20 * time.Millisecond)
					}
				}
				until(t, 12*time.Second, func() bool { return count(a+"/node/db", "outbox where stage='delivered'") == 1 })
				if count(b+"/node/db", "inbox") != 1 || count(h+"/hub/db", "messages") != 1 {
					t.Fatal("duplicate or lost")
				}
			})
		}
	}
}
