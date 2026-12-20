package node

import (
	"context"
	"fmt"

	"github.com/rosie-dacgua/yima-agent-network/internal/hub"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"time"
)

type rig struct {
	a, b *Node
	h    *hub.Hub
	now  int64
	ctx  context.Context
	dir  string
}

func setup(t *testing.T) *rig {
	d := os.Getenv("KILL_DIR")
	if d == "" {
		d, _ = os.MkdirTemp("/tmp", "yn")
	}
	x := &rig{now: wire.Now(), ctx: t.Context(), dir: d}
	clock := func() int64 { return x.now }
	open := func(name, schema, role string) *store.DB {
		db, e := store.Open(d+"/"+name, schema, role)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	x.a = New(open("a", Schema, "node"), "a")
	x.b = New(open("b", Schema, "node"), "b")
	x.h = hub.New(open("h", hub.Schema, "hub"))
	x.h.Now = clock
	identity.Init(d + "/hub")
	hc, _ := identity.Load(d + "/hub")
	s := httptest.NewUnstartedServer(x.h)
	s.TLS = netguard.TLS(hc, x.h.Allowed)
	s.StartTLS()
	t.Cleanup(s.Close)
	for _, n := range []*Node{x.a, x.b} {
		n.Now = clock
		identity.Init(d + "/" + n.Name + "key")
		c, e := identity.Load(d + "/" + n.Name + "key")
		if e != nil {
			t.Fatal(e)
		}
		_, e = x.h.DB.Exec("insert or ignore into nodes values(?,?,'active',1)", n.Name, identity.Finger(c.Leaf))
		if e != nil {
			t.Fatal(e)
		}
		n.Client = netguard.Hub(s.Listener.Addr().String(), identity.Finger(hc.Leaf), c)
		n.URL = s.URL
	}
	return x
}
func send(to, key string) Request {
	return Request{Agent: "cli", Op: "message.send", Args: Args{Message: "hello", Key: key, To: to}}
}
func do(t *testing.T, n *Node, r Request) wire.M {
	t.Helper()
	v, e := n.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func count(t *testing.T, d *store.DB, q string, want int) {
	t.Helper()
	var n int
	if e := d.QueryRow("select count(*) from " + q).Scan(&n); e != nil || n != want {
		t.Fatal(q, n, want, e)
	}
}
func TestA03A04A06A08B02B05(t *testing.T) {
	x := setup(t)
	a, b := x.a, x.b
	ctx := x.ctx
	req := send("b/terminal", "k")
	v := do(t, a, req)
	if v["stage"] != "queued" || do(t, a, req)["id"] != v["id"] {
		t.Fatal(v)
	}
	req.Args.Message = "new"
	if _, e := a.Do(req); e == nil || e.Error() != "idempotency_conflict" {
		t.Fatal(e)
	}
	url := a.URL
	a.URL = "https://127.0.0.1:1"
	a.push(ctx)
	count(t, a.DB, "outbox where stage='queued' and tries=1", 1)
	x.now += 2
	a.URL = url
	if !a.push(ctx) {
		t.Fatal("retry")
	}
	count(t, x.h.DB, "messages where stage='accepted'", 1)
	start := time.Now()
	if !b.poll(ctx, "0") || time.Since(start) > 10*time.Second {
		t.Fatal("restart")
	}
	count(t, b.DB, "inbox", 1)
	_, e := x.h.DB.Exec("update events set acked=null where kind='receipt'")
	if e != nil {
		t.Fatal(e)
	}
	if !a.poll(ctx, "0") {
		t.Fatal("receipt")
	}
	count(t, a.DB, "outbox where stage='delivered'", 1)
	for _, to := range []string{"b/missing", "missing/x"} {
		do(t, a, send(to, ""))
		a.push(ctx)
		b.poll(ctx, "0")
		a.poll(ctx, "0")
	}
	count(t, a.DB, "outbox where reason='no_such_mailbox'", 1)
	count(t, a.DB, "outbox where reason='no_such_node'", 1)
	do(t, a, send("b/terminal", ""))
	a.push(ctx)
	x.now += 259201
	x.h.DB.Do("expire", func(tx store.Tx) { hub.Expire(tx, x.now) })
	a.poll(ctx, "0")
	count(t, a.DB, "outbox where stage='expired' and reason='ttl'", 1)
	_, e = x.h.DB.Exec("with recursive ids(n) as (values(1) union all select n+1 from ids where n<1000) insert into messages select 'f'||n,'','a','b','',0,9999999999,'accepted','' from ids")
	if e != nil {
		t.Fatal(e)
	}
	do(t, a, send("b/terminal", ""))
	var pending string
	if e := a.DB.QueryRow("select data from outbox where stage='queued'").Scan(&pending); e != nil {
		t.Fatal(e)
	}
	if v, code := a.call(ctx, "POST", "messages", decode(pending)); code != 429 || v.Error.Code != "backlog_full" {
		t.Fatal(code, v.Error.Code)
	}
	a.push(ctx)
	count(t, a.DB, "outbox where stage='queued' and tries=1", 1)
	x.h.DB.Exec("update messages set stage='delivered' where id='f1'")
	x.now += 2
	a.push(ctx)
	b.poll(ctx, "0")
	count(t, b.DB, "inbox where stage='delivered'", 2)
}
func TestB06(t *testing.T) {
	x := setup(t)
	n := x.a
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			for j := range 25 {
				r := send("a/terminal", fmt.Sprint(j))
				r.Agent = "codex"
				r.SID = fmt.Sprint(i)
				r.Cwd = fmt.Sprintf("/project%d", i)
				if _, e := n.Do(r); e != nil {
					t.Error(e)
					return
				}
			}
		})
	}
	wg.Wait()
	count(t, n.DB, "inbox", 1000)
	count(t, n.DB, "outbox where stage='delivered'", 1000)
	for range 10 {
		wg.Go(func() {
			for {
				v, e := n.Do(Request{Agent: "cli", Op: "inbox.lease"})
				if e != nil {
					t.Error(e)
					return
				}
				l, ok := v["lease_id"].(string)
				if !ok {
					return
				}
				if _, e = n.Do(Request{Op: "inbox.confirm", Lease: l}); e != nil {
					t.Error(e)
					return
				}
			}
		})
	}
	wg.Wait()
	count(t, n.DB, "outbox where stage='handed'", 1000)
}
func TestB01B02(t *testing.T) {
	if point := os.Getenv("KILL_POINT"); point != "" {
		x := setup(t)
		a, b := x.a, x.b
		kill := func(p string) {
			if p == point {
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
		}
		a.DB.Point = kill
		b.DB.Point = kill
		x.h.DB.Point = kill
		do(t, a, send("b/terminal", "once"))
		a.push(x.ctx)
		b.poll(x.ctx, "0")
		a.poll(x.ctx, "0")
		t.Fatal("point missed", point)
	}
	for _, p := range []string{"message.send", "POST /v1/messages", "sent", "receive", "POST /v1/acks", "acked"} {
		for _, side := range []string{".before", ".after"} {
			t.Run(p+side, func(t *testing.T) {
				d, _ := os.MkdirTemp("/tmp", "kill")
				t.Setenv("KILL_DIR", d)
				cmd := exec.Command(os.Args[0], "-test.run=^TestB01B02$")
				cmd.Env = append(os.Environ(), "KILL_POINT="+p+side)
				out, e := cmd.CombinedOutput()
				if e == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
					t.Fatal(e, string(out))
				}
				x := setup(t)
				if p+side == "message.send.before" {
					count(t, x.a.DB, "outbox", 0)
					do(t, x.a, send("b/terminal", "once"))
				} else {
					count(t, x.a.DB, "outbox", 1)
				}
				for range 2 {
					x.a.push(x.ctx)
					x.b.poll(x.ctx, "0")
					x.a.poll(x.ctx, "0")
				}
				count(t, x.a.DB, "outbox where stage='delivered'", 1)
				count(t, x.b.DB, "inbox", 1)
				count(t, x.h.DB, "messages", 1)
			})
		}
	}
}

func TestB04(t *testing.T) {
	x := setup(t)
	x.h.Now = func() int64 { return x.now + 7200 }
	if !x.a.presence(x.ctx) || do(t, x.a, Request{Op: "doctor", Agent: "cli"})["clock_warning"] != true {
		t.Fatal("no warning")
	}
	r := send("b/terminal", "")
	r.Args.TTL = 1
	do(t, x.a, r)
	x.a.push(x.ctx)
	x.b.poll(x.ctx, "0")
	count(t, x.b.DB, "inbox where stage='delivered'", 1)
	do(t, x.a, r)
	x.a.push(x.ctx)
	x.now += 3601
	if e := x.h.DB.Do("expire", func(tx store.Tx) { hub.Expire(tx, x.h.Now()) }); e != nil {
		t.Fatal(e)
	}
	x.a.poll(x.ctx, "0")
	count(t, x.a.DB, "outbox where stage='expired'", 1)
}
func TestLimitsAndOwnership(t *testing.T) {
	x := setup(t)
	n := x.a
	r := send("a/terminal", "")
	r.Agent = "codex"
	r.Cwd = "/a/d"
	r.Conn = "online"
	r.SID = "s1"
	n.live["online"] = true
	for range 30 {
		do(t, n, r)
	}
	if _, e := n.Do(r); e == nil || e.Error() != "rate_limited" {
		t.Fatal(e)
	}
	x.now += 61
	r.Args.Message = string(make([]byte, 16385))
	if _, e := n.Do(r); e == nil {
		t.Fatal("oversize")
	}
	r.Args.Message = "ok"
	id := do(t, n, r)["id"].(string)
	r.Op = "message.status"
	r.Args = Args{IDs: []string{id}}
	r.SID = "other"
	if _, e := n.Do(r); e == nil {
		t.Fatal("other box status")
	}
	r.Op = "session.register"
	if got := do(t, n, r)["you"]; got != "a/codex-d-2" {
		t.Fatal(got)
	}
	delete(n.live, "online")
	r.SID = "takeover"
	r.Conn = "c2"
	n.live["c2"] = true
	if got := do(t, n, r)["you"]; got != "a/codex-d" {
		t.Fatal(got)
	}
	r.SID = "s1"
	if got := do(t, n, r)["you"]; got != "a/codex-d-2" {
		t.Fatal(got)
	}
}

func TestReceiptRecovery(t *testing.T) {
	x := setup(t)
	a, b, h := x.a, x.b, x.h
	deliver := func() string {
		id := do(t, a, send("b/terminal", ""))["id"].(string)
		if !a.push(x.ctx) || !b.poll(x.ctx, "0") || !a.poll(x.ctx, "0") {
			t.Fatal("delivery")
		}
		return id
	}
	old := deliver()
	if _, err := h.DB.Exec("update messages set accepted=? where id=?", x.now-2592001, old); err != nil {
		t.Fatal(err)
	}
	if err := h.DB.Do("cleanup", func(tx store.Tx) { hub.Expire(tx, x.now) }); err != nil {
		t.Fatal(err)
	}
	fresh := deliver()
	lease := do(t, b, Request{Agent: "cli", Op: "inbox.lease"})["lease_id"].(string)
	do(t, b, Request{Op: "inbox.confirm", Lease: lease})
	count(t, b.DB, "receipts", 2)
	if !b.flush(x.ctx) || !a.poll(x.ctx, "0") {
		t.Fatal("stale receipt blocked valid batch")
	}
	count(t, a.DB, "outbox where stage='handed'", 1)
	count(t, b.DB, "meta where key like 'receipt_failed:%'", 1)
	count(t, b.DB, "receipts", 0)
	for range 2 {
		if _, err := b.DB.Exec("insert into receipts values(?,'handed','',?), (?,'handed','',?)", old, x.now, fresh, x.now); err != nil {
			t.Fatal(err)
		}
		if !b.flush(x.ctx) {
			t.Fatal("retry")
		}
	}
	count(t, h.DB, "events where stage='handed'", 1)
	count(t, b.DB, "meta where key like 'receipt_failed:%'", 1)
}

func TestB06CrossNode(t *testing.T) {
	x := setup(t)
	ctx, cancel := context.WithTimeout(x.ctx, 200*time.Second)
	var services, wg sync.WaitGroup
	for _, n := range []*Node{x.a, x.b} {
		services.Go(func() { n.Sync(ctx) })
	}
	defer func() { cancel(); services.Wait() }()
	for i := range 40 {
		wg.Go(func() {
			for j := range 25 {
				r := send("b/terminal", fmt.Sprint(j))
				r.Agent = "codex"
				r.SID = fmt.Sprint(i)
				r.Cwd = fmt.Sprintf("/project%d", i)
				if _, e := x.a.Do(r); e != nil {
					t.Error(e)
					return
				}
			}
		})
	}
	wg.Wait()
	total := 0
	for ctx.Err() == nil {
		v := do(t, x.b, Request{Agent: "cli", Op: "inbox.lease"})
		if lease, ok := v["lease_id"].(string); ok {
			total += do(t, x.b, Request{Op: "inbox.confirm", Lease: lease})["confirmed"].(int)
			continue
		}
		var n int
		if err := x.a.DB.QueryRow("select count(*) from outbox where stage='handed'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1000 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if total != 1000 {
		t.Fatal("confirmed", total)
	}
	count(t, x.a.DB, "outbox where stage='handed'", 1000)
	count(t, x.h.DB, "messages where stage='handed'", 1000)
	count(t, x.h.DB, "events where stage='handed'", 1000)
	count(t, x.b.DB, "inbox where stage='handed'", 1000)
}

func TestColdRejection(t *testing.T) {
	x := setup(t)
	for _, state := range []string{"revoked", "active"} {
		if _, err := x.h.DB.Exec("update nodes set state=? where name='a'", state); err != nil {
			t.Fatal(err)
		}
		_, s := x.a.call(x.ctx, "GET", "health", nil)
		status := do(t, x.a, Request{Agent: "cli", Op: "doctor"})["connection"]
		t.Log(state, status)
		if state == "revoked" && (s != 0 || !x.a.isPaused() || status != "tls_rejected_by_hub") {
			t.Fatal(s, status)
		}
		if state == "active" && (s != 200 || x.a.isPaused()) {
			t.Fatal(s, status)
		}
	}
}

func TestStaleAndBytes(t *testing.T) {
	x := setup(t)
	do(t, x.a, send("b/terminal", ""))
	var data string
	if err := x.a.DB.QueryRow("select data from outbox").Scan(&data); err != nil {
		t.Fatal(err)
	}
	m := decode(data)
	for _, delta := range []int64{15 * 86400, -2 * 86400} {
		x.h.Now = func() int64 { return x.now + delta }
		if r, s := x.a.call(x.ctx, "POST", "messages", m); s != 400 || r.Error.Code != "stale_id" {
			t.Fatal(s, r)
		}
	}
	x.h.Now = x.a.Now
	if _, err := x.h.DB.Exec("insert into messages values('full','','a','b',zeroblob(?),0,9999999999,'accepted','')", 50<<20); err != nil {
		t.Fatal(err)
	}
	if r, s := x.a.call(x.ctx, "POST", "messages", m); s != 429 || r.Error.Code != "backlog_full" {
		t.Fatal(s, r)
	}
	if _, err := x.h.DB.Exec("update messages set envelope='' where id='full'"); err != nil {
		t.Fatal(err)
	}
	if !x.a.push(x.ctx) {
		t.Fatal("capacity not released")
	}
	count(t, x.a.DB, "outbox where stage='accepted'", 1)
}

func TestRecoveryWake(t *testing.T) {
	x := setup(t)
	for _, err := range []error{syscall.EHOSTUNREACH, syscall.ENETUNREACH} {
		if classify(err) != "network_unreachable" {
			t.Fatal(err)
		}
	}
	do(t, x.a, send("b/terminal", ""))
	if _, err := x.a.DB.Exec("update outbox set next=?", x.now+60); err != nil {
		t.Fatal(err)
	}
	if x.a.push(x.ctx) {
		t.Fatal("early retry")
	}
	if !x.a.presence(x.ctx) || !x.a.push(x.ctx) {
		t.Fatal("delayed on recovery")
	}
	for range 100 {
		if d := delay(100); d < 45 || d > 60 {
			t.Fatal(d)
		}
	}
}

func TestReceiptCommitRetry(t *testing.T) {
	x := setup(t)
	a, b := x.a, x.b
	id := do(t, a, send("b/terminal", ""))["id"].(string)
	if !a.push(x.ctx) || !b.poll(x.ctx, "0") {
		t.Fatal("delivery")
	}
	lease := do(t, b, Request{Agent: "cli", Op: "inbox.lease"})["lease_id"].(string)
	do(t, b, Request{Op: "inbox.confirm", Lease: lease})
	b.DB.Point = func(point string) {
		if point == "flushed.before" {
			panic(syscall.EIO)
		}
	}
	if b.flush(x.ctx) {
		t.Fatal("lost local commit")
	}
	b.DB.Point = nil
	count(t, b.DB, "receipts", 1)
	count(t, x.h.DB, "events where stage='handed'", 1)
	if !b.flush(x.ctx) {
		t.Fatal("retry")
	}
	count(t, x.h.DB, "events where stage='handed'", 1)
	count(t, b.DB, "receipts", 0)
	if _, err := x.h.DB.Exec("insert into messages values('other','','b','a','',0,0,'delivered','')"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.DB.Exec("insert into receipts values('other','handed','',?),('invalid','bad','',?),(?,'replied','',?)", x.now, x.now, id, x.now); err != nil {
		t.Fatal(err)
	}
	if _, err := x.h.DB.Exec("update nodes set state='revoked' where name='b'"); err != nil {
		t.Fatal(err)
	}
	if b.flush(x.ctx) || !b.isPaused() {
		t.Fatal("auth failure consumed")
	}
	count(t, b.DB, "receipts", 3)
	count(t, b.DB, "meta where key glob 'receipt_failed:*'", 0)
	if _, err := x.h.DB.Exec("update nodes set state='active' where name='b'"); err != nil {
		t.Fatal(err)
	}
	if !b.presence(x.ctx) || !b.flush(x.ctx) || !a.poll(x.ctx, "0") {
		t.Fatal("resume")
	}
	count(t, a.DB, "outbox where stage='replied'", 1)
	count(t, b.DB, "meta where key glob 'receipt_failed:*'", 2)
	count(t, b.DB, "receipts", 0)
	count(t, x.h.DB, "messages where id='other' and stage='delivered'", 1)
}
