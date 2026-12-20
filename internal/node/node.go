package node

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"github.com/google/uuid"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const Schema = `
create table boxes(name text primary key,agent text,cwd text,sid text,host text,seen integer,conn text);
insert into boxes values('terminal','cli','','','',0,'');
create table outbox(id text primary key,box text,idem text,hash text,data text,stage text,reason text,created integer,updated integer,expires integer,next integer,tries integer,unique(box,idem));
create index retry on outbox(stage,next);
create table inbox(id text primary key,box text,data text,received integer,expires integer,stage text,lease text,until integer,deliveries integer,notified integer,reason text);
create index unread on inbox(box,stage);
create table receipts(id text,stage text,reason text,created integer,primary key(id,stage));
create table sessions(sid text primary key,box text);
create table rates(box text,thread text,ts integer);
create index rate on rates(ts);
`

type Node struct {
	DB         *store.DB
	Name       string
	Now        func() int64
	Client     *http.Client
	URL        string
	mu         sync.Mutex
	live       map[string]bool
	peers      []wire.Peer
	status     string
	paused     bool
	asof, skew int64
	wake       chan struct{}
	changed    chan struct{}
}

func New(db *store.DB, name string) *Node {
	return &Node{DB: db, Name: name, Now: wire.Now, live: map[string]bool{}, status: "unpaired", wake: make(chan struct{}, 1), changed: make(chan struct{}, 1)}
}
func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

type Args struct {
	To      string   `json:"to,omitempty"`
	Message string   `json:"message,omitempty"`
	Reply   string   `json:"reply_to,omitempty"`
	Key     string   `json:"idempotency_key,omitempty"`
	TTL     int      `json:"ttl_hours,omitempty"`
	Wait    int      `json:"wait_secs,omitempty"`
	Offline bool     `json:"include_offline,omitempty"`
	IDs     []string `json:"ids,omitempty"`
}
type PairScope struct {
	Self, Peer string
	Peers      []string `json:",omitempty"`
}

func (s *PairScope) Allows(addr string) bool {
	return s == nil || (addr != "" && addr != s.Self && (addr == s.Peer || slices.Contains(s.Peers, addr)))
}

type Request struct {
	// Set only by the paired HTTP adapter. Older nodes reject unknown fields.
	Pair                                                *PairScope `json:",omitempty"`
	Op, Agent, SID, Cwd, Host, Conn, Box, Lease, Target string
	Args                                                Args
	Active                                              bool
	Event                                               string
}

func bad(code string) { panic(errors.New(code)) }
func check(ok bool) {
	if !ok {
		bad("bad_request")
	}
}

var replace = regexp.MustCompile("[^a-z0-9-]+")

func (n *Node) online(agent, conn string, seen int64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return agent == "cli" || n.live[conn] && (agent != "codex" || seen > n.Now()-43200)
}
func (n *Node) register(t store.Tx, r Request) (string, bool) {
	if r.Agent == "cli" {
		return "terminal", false
	}
	check((r.Agent == "claude" || r.Agent == "codex") && r.SID != "" && r.Box != "terminal" && (r.Box == "" || wire.Name.MatchString(r.Box)))
	sid := r.Agent + ":" + r.SID
	var name, conn, host string
	t.One("select box from sessions where sid=?", sid)(&name)
	if name == "" && r.Agent == "claude" && r.Host != "" {
		t.One("select name from boxes where agent='claude' and host=? order by seen desc limit 1", r.Host)(&name)
	}
	if name == "" {
		base := r.Box
		if base == "" {
			dir := strings.Trim(replace.ReplaceAllString(strings.ToLower(filepath.Base(r.Cwd)), "-"), "-")
			home, _ := os.UserHomeDir()
			if dir == "" || r.Cwd == home || r.Cwd == "/" {
				dir = fmt.Sprintf("%x", sha256.Sum256([]byte(r.SID)))[:6]
			}
			base = r.Agent + "-" + dir
			base = base[:min(32, len(base))]
		}
		for i := 1; ; i++ {
			name = base
			if i > 1 {
				suffix := fmt.Sprintf("-%d", i)
				name = base[:min(len(base), 32-len(suffix))] + suffix
			}
			var agent, cwd, old string
			var seen int64
			if !t.One("select agent,cwd,conn,seen from boxes where name=?", name)(&agent, &cwd, &old, &seen) {
				t.Run("insert into boxes values(?,?,?,?,?,?,?)", name, r.Agent, r.Cwd, sid, r.Host, n.Now(), r.Conn)
				break
			}
			if agent == r.Agent && cwd == r.Cwd && !n.online(agent, old, seen) {
				t.Run("delete from sessions where box=?", name)
				t.Run("update boxes set sid=?,host=?,conn=? where name=?", sid, r.Host, r.Conn, name)
				break
			}
		}
		signal(n.changed)
	}
	t.Run("insert or replace into sessions values(?,?)", sid, name)
	t.One("select conn,host from boxes where name=?", name)(&conn, &host)
	if r.Conn != "" && conn != r.Conn {
		signal(n.changed)
		conn = r.Conn
	}
	if r.Host != "" {
		host = r.Host
	}
	t.Run("update boxes set seen=?,conn=?,host=? where name=?", n.Now(), conn, host, name)
	return name, r.Box != "" && name != r.Box
}
func (n *Node) boxes(t store.Tx) []wire.Box {
	boxes := []wire.Box{}
	t.Each("select name,agent,cwd,conn,seen from boxes order by name", func(r *sql.Rows) {
		var b wire.Box
		var conn, cwd string
		store.Must(r.Scan(&b.Name, &b.Agent, &cwd, &conn, &b.Seen))
		b.Online = n.online(b.Agent, conn, b.Seen)
		if cwd != "" && cwd != "/" {
			b.Dir = filepath.Base(cwd)
		}
		boxes = append(boxes, b)
	})
	return boxes
}
func (n *Node) Do(r Request) (wire.M, error) {
	var out wire.M
	now := n.Now()
	e := n.DB.Do(r.Op, func(t store.Tx) {
		if r.Op == "mailbox.rename" || r.Op == "mailbox.bind" {
			check(wire.Name.MatchString(r.Target) && r.Target != "terminal" && r.Box != "terminal")
			if r.Op == "mailbox.rename" {
				check(t.Run("update boxes set name=? where name=?", r.Target, r.Box) == 1)
				for _, tab := range []string{"sessions", "inbox", "outbox", "rates"} {
					t.Run("update "+tab+" set box=? where box=?", r.Target, r.Box)
				}
			} else {
				check(r.SID != "" && (r.Agent == "claude" || r.Agent == "codex") && t.Count("select count(*) from boxes where name=? and agent=?", r.Target, r.Agent) == 1)
				t.Run("insert or replace into sessions values(?,?)", r.Agent+":"+r.SID, r.Target)
			}
			signal(n.changed)
			out = wire.M{"mailbox": r.Target}
			return
		}
		if r.Op == "inbox.confirm" {
			check(r.Lease != "")
			var ids []string
			t.Each("select id from inbox where lease=? and stage in ('delivered','expired')", func(row *sql.Rows) { var id string; store.Must(row.Scan(&id)); ids = append(ids, id) }, r.Lease)
			for _, id := range ids {
				receipt(t, id, "handed", "", now)
			}
			out = wire.M{"confirmed": len(ids)}
			return
		}
		box, conflict := n.register(t, r)
		you := n.Name + "/" + box
		if r.Pair != nil {
			check(!conflict && you == r.Pair.Self && ((r.Pair.Peer != "" && len(r.Pair.Peers) == 0 && r.Pair.Peer != you) || (r.Pair.Peer == "" && len(r.Pair.Peers) > 0 && len(r.Pair.Peers) <= 63 && !slices.Contains(r.Pair.Peers, you))))
		}
		unread := func() int64 {
			return t.Count("select count(*) from inbox where box=? and stage='delivered' and expires>?", box, now)
		}
		n.mu.Lock()
		status, asof, skew, peers := n.status, n.asof, n.skew, n.peers
		n.mu.Unlock()
		hub := "offline"
		if status == "online" && asof >= now-90 {
			hub = "online"
		}
		switch r.Op {
		case "doctor":
			out = wire.M{"failed_receipts": t.Count("select count(*) from meta where key glob 'receipt_failed:*'"), "node": n.Name, "connection": status, "as_of": asof, "clock_delta_s": skew, "clock_warning": skew > 300 || skew < -300, "queued": t.Count("select count(*) from outbox where stage='queued'")}
		case "session.register":
			out = wire.M{"you": you}
		case "directory":
			list := []wire.M{}
			for _, p := range append(append([]wire.Peer{}, peers...), wire.Peer{Name: n.Name, Online: true, Boxes: n.boxes(t)}) {
				if p.Name == n.Name && p.Seen != 0 {
					continue
				}
				for _, b := range p.Boxes {
					online := b.Online && p.Online && (p.Name == n.Name || hub == "online")
					addr := p.Name + "/" + b.Name
					if r.Pair.Allows(addr) && addr != you && (online || r.Args.Offline) {
						list = append(list, wire.M{"address": addr, "agent": b.Agent, "dir": b.Dir, "online": online, "last_seen_at": b.Seen})
					}
				}
			}
			out = wire.M{"you": you, "hub": hub, "as_of": asof, "peers": list}
		case "message.send":
			check(r.Pair.Allows(r.Args.To) || (r.Args.Reply != "" && r.Args.To == ""))
			out = n.send(t, box, r, now)
			if hub == "offline" && out["stage"] == "queued" {
				out["note"] = "hub offline, queued locally"
			}
		case "message.status":
			check(len(r.Args.IDs) > 0 && len(r.Args.IDs) <= 20)
			list := []wire.M{}
			for _, id := range r.Args.IDs {
				var data, s, reason string
				var at int64
				if !t.One("select data,stage,reason,updated from outbox where box=? and id=?", box, id)(&data, &s, &reason, &at) {
					bad("unknown_message")
				}
				to := decode(data).To.String()
				check(r.Pair.Allows(to))
				list = append(list, wire.M{"id": id, "stage": s, "to": to, "reason": reason, "as_of": at})
			}
			out = wire.M{"messages": list}
		case "inbox.lease":
			lease := uuid.NewString()
			list := []wire.M{}
			size := 0
			full := false
			query := "select data,received,deliveries from inbox where box=? and stage='delivered' and expires>? and until<=?"
			args := []any{box, now, now}
			if r.Pair != nil {
				peers := r.Pair.Peers
				if r.Pair.Peer != "" {
					peers = []string{r.Pair.Peer}
				}
				query += " and json_extract(data,'$.from.node')||'/'||json_extract(data,'$.from.mailbox') in (select value from json_each(?)) and json_extract(data,'$.to.node')||'/'||json_extract(data,'$.to.mailbox')=?"
				args = append(args, wire.JSON(peers), r.Pair.Self)
			}
			t.Each(query+" order by rowid limit 100", func(row *sql.Rows) {
				if full {
					return
				}
				var data string
				var ts, d int64
				store.Must(row.Scan(&data, &ts, &d))
				m := decode(data)
				size += len(m.Body)
				if size > 16384 {
					full = true
					return
				}
				list = append(list, wire.M{"id": m.ID, "from": m.From.String(), "thread_id": m.Thread, "reply_to": m.Reply, "received_at": ts, "trust": "peer", "redelivered": d > 0, "body": m.Body})
			}, args...)
			for _, v := range list {
				t.Run("update inbox set lease=?,until=?,deliveries=deliveries+1 where id=?", lease, now+30, v["id"])
			}
			out = wire.M{"you": you, "messages": list}
			if r.Pair == nil {
				out["remaining"] = unread() - int64(len(list))
			}
			if len(list) > 0 {
				out["lease_id"] = lease
			}
		case "hook.notice":
			var count int64
			if !r.Active {
				count = t.Run("update inbox set notified=? where box=? and notified is null and stage='delivered' and expires>?", now, box, now)
			}
			out = wire.M{"you": you, "new": count}
		default:
			bad("bad_request")
		}
		if r.Pair == nil && r.Op != "inbox.lease" {
			out["unread"] = unread()
		}
		if conflict {
			out["mailbox_notice"] = "requested name occupied, using " + you
		}
	})
	if e == nil && (r.Op == "message.send" || r.Op == "inbox.confirm") {
		signal(n.wake)
	}
	return out, e
}
func decode(data string) wire.Message {
	var m wire.Message
	store.Must(json.Unmarshal([]byte(data), &m))
	return m
}
func (n *Node) send(t store.Tx, box string, r Request, now int64) wire.M {
	a := r.Args
	check(wire.BodyOK(a.Message) && len(a.Key) <= 256 && a.TTL >= 0 && a.TTL <= 168)
	if a.TTL == 0 {
		a.TTL = 72
	}
	hash := wire.Hash(wire.JSON(a))
	var key any
	if a.Key != "" {
		key = a.Key
		var id, stage, prev, data string
		t.Run("update outbox set idem=null where box=? and idem=? and created<=?", box, key, now-604800)
		if t.One("select id,stage,hash,data from outbox where box=? and idem=?", box, key)(&id, &stage, &prev, &data) {
			check(r.Pair.Allows(decode(data).To.String()))
			if prev != hash {
				bad("idempotency_conflict")
			}
			return wire.M{"id": id, "stage": stage, "duplicate": true, "to": decode(data).To.String(), "note": ""}
		}
	}
	id := uuid.Must(uuid.NewV7()).String()
	m := wire.Message{V: 1, ID: id, Thread: id, From: wire.Address{Node: n.Name, Mailbox: box}, Origin: "mcp", Body: a.Message, TTL: int64(a.TTL) * 3600}
	if r.Agent == "cli" {
		m.Origin = "cli"
	}
	if a.Reply != "" {
		var data string
		if !t.One("select data from inbox where id=? and box=? and stage not in ('refused','expired')", a.Reply, box)(&data) {
			bad("invalid_reply")
		}
		orig := decode(data)
		if r.Pair != nil && (!r.Pair.Allows(orig.From.String()) || orig.To.String() != r.Pair.Self || (a.To != "" && a.To != orig.From.String())) {
			bad("invalid_reply")
		}
		m.Thread = orig.Thread
		m.Reply = &a.Reply
		if a.To == "" {
			a.To = orig.From.String()
		}
	}
	m.To.Node, m.To.Mailbox, _ = strings.Cut(a.To, "/")
	check(m.To.Valid())
	m.Digest = m.Sum()
	if t.Count("select count(*) from rates where box=? and ts>?", box, now-60) >= 30 || t.Count("select count(*) from rates where thread=? and ts>?", m.Thread, now-3600) >= 40 {
		bad("rate_limited")
	}
	t.Run("insert into rates values(?,?,?)", box, m.Thread, now)
	t.Run("insert into outbox values(?,?,?,?,?,'queued','',?,?,?,?,0)", id, box, key, hash, wire.JSON(m), now, now, now+m.TTL, now)
	stage := "queued"
	if m.To.Node == n.Name {
		stage = n.receive(t, m, now)
		reason := ""
		if stage == "refused" {
			reason = "no_such_mailbox"
		}
		advance(t, id, stage, reason, now)
	}
	if a.Reply != "" {
		receipt(t, a.Reply, "replied", "", now)
	}
	return wire.M{"id": id, "stage": stage, "duplicate": false, "to": a.To, "note": ""}
}
func advance(t store.Tx, id, stage, reason string, now int64) {
	var old, data string
	if !t.One("select stage,data from outbox where id=?", id)(&old, &data) || wire.Rank[stage] <= wire.Rank[old] {
		return
	}
	if wire.Rank[stage] >= 20 {
		m := decode(data)
		m.Body = ""
		data = wire.JSON(m)
	}
	t.Run("update outbox set stage=?,reason=?,updated=?,data=? where id=?", stage, reason, now, data, id)
}
func receipt(t store.Tx, id, s, reason string, now int64) {
	var old, data string
	if !t.One("select stage,data from inbox where id=?", id)(&old, &data) || wire.Rank[old] >= wire.Rank[s] {
		return
	}
	t.Run("update inbox set stage=?,reason=? where id=?", s, reason, id)
	m := decode(data)
	if m.From.Node == m.To.Node {
		advance(t, id, s, reason, now)
	} else {
		t.Run("insert or ignore into receipts values(?,?,?,?)", id, s, reason, now)
	}
}
func (n *Node) receive(t store.Tx, m wire.Message, now int64) string {
	check(m.To.Node == n.Name && m.Digest == m.Sum() && wire.BodyOK(m.Body))
	var stage, data string
	if t.One("select stage,data from inbox where id=?", m.ID)(&stage, &data) {
		check(decode(data).Digest == m.Digest)
		// A restored hub may have lost a previously acknowledged receipt.
		if m.From.Node != n.Name && wire.Rank[stage] > wire.Rank["delivered"] {
			t.Run("insert or ignore into receipts select id,stage,reason,? from inbox where id=?", now, m.ID)
		}
		return stage
	}
	stage = "delivered"
	reason := ""
	if t.Count("select count(*) from boxes where name=?", m.To.Mailbox) == 0 {
		stage = "refused"
		reason = "no_such_mailbox"
		m.Body = ""
	}
	t.Run("insert into inbox values(?,?,?,?,?,?, '',0,0,null,?)", m.ID, m.To.Mailbox, wire.JSON(m), now, now+m.TTL, stage, reason)
	if m.From.Node != n.Name {
		t.Run("insert into receipts values(?,?,?,?)", m.ID, stage, reason, now)
	}
	return stage
}
func (n *Node) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/live" {
		id := uuid.NewString()
		n.mu.Lock()
		n.live[id] = true
		n.mu.Unlock()
		fmt.Fprintln(w, id)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		n.mu.Lock()
		delete(n.live, id)
		n.mu.Unlock()
		signal(n.changed)
		return
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 131073))
	var req Request
	if len(b) > 131072 || !wire.Decode(b, &req) || req.Args.Wait < 0 || req.Args.Wait > 45 {
		http.Error(w, "bad_request", 400)
		return
	}
	end := time.Now().Add(time.Duration(req.Args.Wait) * time.Second)
	for {
		out, e := n.Do(req)
		if e != nil {
			code := "storage_error"
			switch e.Error() {
			case "bad_request", "unknown_message", "invalid_reply", "idempotency_conflict", "rate_limited":
				code = e.Error()
			}
			out = wire.M{"error": code}
		}
		if req.Op != "inbox.lease" || e != nil || out["lease_id"] != nil || !time.Now().Before(end) {
			io.WriteString(w, wire.JSON(out))
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
}
func (n *Node) Run(ctx context.Context, d string) error {
	l, e := netguard.Socket(d + "/sock")
	if e != nil {
		return e
	}
	s := &http.Server{Handler: n, ReadTimeout: 5 * time.Second}
	defer context.AfterFunc(ctx, func() { s.Close() })()
	go n.Sync(ctx)
	return s.Serve(l)
}
