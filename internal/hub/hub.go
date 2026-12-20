package hub

import (
	"context"
	"crypto/tls"
	"database/sql"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const Schema = `
create table nodes(name text primary key,spki text unique,state text,added integer);
create table messages(id text primary key,digest text,sender text,dest text,envelope text,accepted integer,expires integer,stage text,reason text);
create index pending on messages(dest,stage);
create table events(seq integer primary key autoincrement,dest text,kind text,id text,stage text,reason text,created integer,acked integer,unique(dest,kind,id,stage));
create index queue on events(dest,acked,seq);`

type Hub struct {
	DB      *store.DB
	Now     func() int64
	mu      sync.Mutex
	peers   map[string]wire.Peer
	poll    map[string]chan struct{}
	rev     int64
	changed chan struct{}
}

func New(db *store.DB) *Hub {
	return &Hub{changed: make(chan struct{}), DB: db, Now: wire.Now, peers: map[string]wire.Peer{}, poll: map[string]chan struct{}{}}
}

type failure struct {
	status int
	code   string
}

func (f failure) Error() string { return f.code }
func require(ok bool, status int, code string) {
	if !ok {
		panic(failure{status, code})
	}
}
func fail(w http.ResponseWriter, s int, c string) {
	w.WriteHeader(s)
	io.WriteString(w, wire.JSON(wire.M{"error": wire.M{"code": c, "message": c, "retryable": s == 429 || s == 503}}))
}
func (h *Hub) Allowed(pin string) bool {
	var x int
	return h.DB.QueryRow("select 1 from nodes where spki=? and state='active'", pin).Scan(&x) == nil
}
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.TLS == nil || len(r.TLS.PeerCertificates) != 1 {
		fail(w, 403, "unknown_node")
		return
	}
	pin := identity.Finger(r.TLS.PeerCertificates[0])
	b, e := io.ReadAll(io.LimitReader(r.Body, 65537))
	if e != nil || r.Method == "GET" && len(b) > 0 {
		fail(w, 400, "bad_request")
		return
	}
	if len(b) > 65536 {
		fail(w, 413, "too_large")
		return
	}
	route := r.Method + " " + r.URL.Path
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	if wait > 25 {
		wait = 25
	}
	until := time.Now().Add(time.Duration(wait) * time.Second)
	var cancel chan struct{}
	if route == "GET /v1/events" {
		h.mu.Lock()
		if prev := h.poll[pin]; prev != nil {
			close(prev)
		}
		cancel = make(chan struct{})
		h.poll[pin] = cancel
		h.mu.Unlock()
		defer func() {
			h.mu.Lock()
			if h.poll[pin] == cancel {
				delete(h.poll, pin)
			}
			h.mu.Unlock()
		}()
	}
	for {
		// Subscribe before reading to avoid missing a concurrent commit.
		h.mu.Lock()
		changed := h.changed
		h.mu.Unlock()
		var out wire.M
		e = h.DB.Do(route, func(t store.Tx) {
			var name, state string
			require(t.One("select name,state from nodes where spki=?", pin)(&name, &state), 403, "unknown_node")
			require(state == "active", 403, "revoked")
			out = h.handle(t, name, route, b)
		})
		if e != nil {
			if x, ok := e.(failure); ok {
				fail(w, x.status, x.code)
			} else {
				fail(w, 503, "busy")
			}
			return
		}
		if route == "POST /v1/messages" || route == "POST /v1/receipts" || route == "POST /v1/acks" {
			h.mu.Lock()
			close(h.changed)
			h.changed = make(chan struct{})
			h.mu.Unlock()
		}
		if cancel == nil || len(out["events"].([]wire.Event)) > 0 || !time.Now().Before(until) {
			io.WriteString(w, wire.JSON(out))
			return
		}
		// Administrative revocations and expiry may originate outside this handler.
	waitForChange:
		for {
			select {
			case <-r.Context().Done():
				return
			case <-cancel:
				io.WriteString(w, wire.JSON(out))
				return
			case <-changed:
				break waitForChange
			case <-time.After(min(500*time.Millisecond, time.Until(until))):
				if !time.Now().Before(until) || !h.Allowed(pin) {
					break waitForChange
				}
				// Expiry can generate receipts outside HTTP.
				var pending int
				if h.DB.QueryRow("select 1 from events where dest=(select name from nodes where spki=?) and acked is null limit 1", pin).Scan(&pending) != sql.ErrNoRows {
					break waitForChange
				}
			}
		}
	}
}
func merge(t store.Tx, id, node, stage, reason string, now int64) {
	var sender, dest, old string
	require(t.One("select sender,dest,stage from messages where id=?", id)(&sender, &dest, &old), 404, "message_missing")
	require(dest == node, 403, "not_recipient")
	if wire.Rank[stage] <= wire.Rank[old] {
		return
	}
	t.Run("update messages set stage=?,reason=?,envelope='' where id=?", stage, reason, id)
	t.Run("update events set acked=? where kind='message' and id=? and acked is null", now, id)
	t.Run("insert or ignore into events(dest,kind,id,stage,reason,created) values(?,'receipt',?,?,?,?)", sender, id, stage, reason, now)
}
func Expire(t store.Tx, now int64) {
	var expired [][2]string
	t.Each("select id,dest from messages where stage='accepted' and expires<=?", func(r *sql.Rows) { var v [2]string; store.Must(r.Scan(&v[0], &v[1])); expired = append(expired, v) }, now)
	for _, v := range expired {
		merge(t, v[0], v[1], "expired", "ttl", now)
	}
	t.Run("delete from events where id in (select id from messages where accepted<?)", now-30*86400)
	t.Run("delete from messages where accepted<?", now-30*86400)
}
func (h *Hub) handle(t store.Tx, name, route string, b []byte) wire.M {
	now := h.Now()
	var epoch string
	t.One("select value from meta where key='epoch'")(&epoch)
	read := func(dst any) { require(wire.Decode(b, dst), 400, "bad_request") }
	switch route {
	case "GET /v1/health":
		return wire.M{"version": "1.0.0", "schema": 1, "epoch": epoch, "now": now}
	case "POST /v1/messages":
		var m wire.Message
		read(&m)
		require(m.From.Node == name, 403, "sender_mismatch")
		if c := m.Check(now); c != "" {
			panic(failure{400, c})
		}
		var digest, stage, reason string
		if t.One("select digest,stage,reason from messages where id=?", m.ID)(&digest, &stage, &reason) {
			require(digest == m.Digest, 409, "id_conflict")
			return wire.M{"id": m.ID, "stage": stage, "reason": reason, "duplicate": true}
		}
		require(t.Count("select count(*) from nodes where name=? and state='active'", m.To.Node) > 0, 404, "no_such_node")
		var count, size int
		t.One("select count(*),coalesce(sum(length(cast(envelope as blob))),0) from messages where dest=? and stage='accepted'", m.To.Node)(&count, &size)
		data := wire.JSON(m)
		require(count < 1000 && size+len(data) <= 50<<20, 429, "backlog_full")
		t.Run("insert into messages values(?,?,?,?,?,?,?,'accepted','')", m.ID, m.Digest, name, m.To.Node, data, now, now+m.TTL)
		t.Run("insert into events(dest,kind,id,stage,reason,created) values(?,'message',?,'accepted','',?)", m.To.Node, m.ID, now)
		return wire.M{"id": m.ID, "stage": "accepted", "duplicate": false}
	case "GET /v1/events":
		events := []wire.Event{}
		t.Each("select e.seq,e.kind,e.id,e.stage,e.reason,m.envelope,m.expires from events e join messages m on m.id=e.id where e.dest=? and e.acked is null and (e.kind='receipt' or m.expires>?) order by seq limit 20", func(r *sql.Rows) {
			var v wire.Event
			var data string
			var exp int64
			store.Must(r.Scan(&v.Seq, &v.Kind, &v.ID, &v.Stage, &v.Reason, &data, &exp))
			if v.Kind == "message" {
				var m wire.Message
				require(wire.Decode([]byte(data), &m), 503, "busy")
				m.TTL = exp - now
				v.Message = &m
				v.ID = ""
				v.Stage = ""
			}
			events = append(events, v)
		}, name, now)
		return wire.M{"epoch": epoch, "events": events}
	case "POST /v1/acks":
		var a struct{ Seqs []int64 }
		read(&a)
		require(len(a.Seqs) > 0 && len(a.Seqs) <= 20, 400, "bad_request")
		for _, seq := range a.Seqs {
			var id, k string
			require(t.One("select id,kind from events where seq=? and dest=?", seq, name)(&id, &k), 403, "not_recipient")
			t.Run("update events set acked=? where seq=? and acked is null", now, seq)
			if k == "message" {
				merge(t, id, name, "delivered", "", now)
			}
		}
		return wire.M{"acked": len(a.Seqs)}
	case "POST /v1/receipts":
		var a struct{ Receipts []wire.Receipt }
		read(&a)
		require(len(a.Receipts) > 0 && len(a.Receipts) <= 100, 400, "bad_request")
		for _, v := range a.Receipts {
			require(wire.Rank[v.Stage] >= 25 && (v.Reason == "" || v.Reason == "ttl" || v.Reason == "no_such_mailbox"), 400, "bad_request")
			merge(t, v.ID, name, v.Stage, v.Reason, now)
		}
		return wire.M{"recorded": len(a.Receipts)}
	case "PUT /v1/presence", "GET /v1/directory":
		h.mu.Lock()
		defer h.mu.Unlock()
		if strings.HasPrefix(route, "PUT") {
			var a struct{ Mailboxes []wire.Box }
			read(&a)
			for _, v := range a.Mailboxes {
				require(wire.Name.MatchString(v.Name) && (v.Dir == "" || filepath.Base(v.Dir) == v.Dir) && len(v.Dir) <= 255 && wire.Name.MatchString(v.Agent), 400, "bad_request")
			}
			h.peers[name] = wire.Peer{Name: name, Online: true, Seen: now, Boxes: a.Mailboxes}
			h.rev++
			return wire.M{"rev": h.rev}
		}
		nodes := []wire.Peer{}
		t.Each("select name from nodes where state='active' order by name", func(r *sql.Rows) {
			var n string
			store.Must(r.Scan(&n))
			p := h.peers[n]
			p.Name = n
			p.Online = p.Seen > now-90
			nodes = append(nodes, p)
		})
		return wire.M{"rev": h.rev, "nodes": nodes}
	}
	panic(failure{400, "bad_request"})
}
func (h *Hub) Run(ctx context.Context, c tls.Certificate, addrs []string) error {
	if len(addrs) == 0 {
		return netguard.Denied
	}
	for _, a := range addrs {
		if !netguard.Allowed(a) {
			return netguard.Denied
		}
	}
	for _, a := range addrs {
		go func() {
			for ctx.Err() == nil {
				l, e := netguard.Listen(a)
				if e != nil {
					h.DB.Log("bind_failed")
				}
				if e == nil {
					srv := &http.Server{Handler: h, ReadTimeout: 10 * time.Second, WriteTimeout: 33 * time.Second, IdleTimeout: 60 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
					stop := context.AfterFunc(ctx, func() { srv.Close() })
					srv.Serve(tls.NewListener(l, netguard.TLS(c, h.Allowed)))
					stop()
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(3 * time.Second):
				}
			}
		}()
	}
	for {
		h.DB.Do("expire", func(t store.Tx) { Expire(t, h.Now()) })
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}
