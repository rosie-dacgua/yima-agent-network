package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"
)

type response struct {
	Error                struct{ Code string }
	Stage, Reason, Epoch string
	Recorded             int
	Now                  int64
	Events               []wire.Event
	Nodes                []wire.Peer
}

func classify(e error) string {
	var ne net.Error
	switch {
	case errors.Is(e, netguard.Mismatch):
		return "fingerprint_mismatch"
	case errors.Is(e, syscall.EPERM), errors.Is(e, syscall.EACCES):
		return "permission_denied"
	case errors.Is(e, syscall.EHOSTUNREACH), errors.Is(e, syscall.ENETUNREACH):
		return "network_unreachable"
	case strings.Contains(e.Error(), "remote error: tls: bad certificate"):
		return "tls_rejected_by_hub"
	case errors.Is(e, syscall.ECONNREFUSED):
		return "port_refused"
	case errors.As(e, &ne) && ne.Timeout():
		return "timeout"
	}
	return "connection_failed"
}
func (n *Node) call(ctx context.Context, method, path string, in any) (response, int) {
	var v response
	var data string
	if in != nil {
		data = wire.JSON(in)
	}
	req, e := http.NewRequestWithContext(ctx, method, n.URL+"/v1/"+path, strings.NewReader(data))
	if e != nil {
		return v, 0
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := n.Client.Do(req)
	if e != nil {
		n.mu.Lock()
		if !n.paused {
			n.status = classify(e)
			n.paused = n.status == "tls_rejected_by_hub"
		}
		n.mu.Unlock()
		return v, 0
	}
	defer res.Body.Close()
	if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&v) != nil {
		return response{}, 0
	}
	n.mu.Lock()
	recovered := false
	if res.StatusCode == 200 {
		if path == "health" {
			n.paused = false
		}
		if !n.paused {
			recovered = n.status != "online"
			n.status = "online"
		}
		n.asof = n.Now()
		if path == "health" {
			n.skew = v.Now - n.asof
		}
	} else if res.StatusCode == 403 {
		if v.Error.Code == "revoked" || v.Error.Code == "unknown_node" {
			n.paused = true
			n.status = v.Error.Code
		}
	}
	n.mu.Unlock()
	if recovered {
		if _, err := n.DB.Exec("update outbox set next=0 where stage='queued' and expires>? and next>?", n.Now(), n.Now()); err == nil {
			signal(n.wake)
		} else {
			n.DB.Log("storage_error")
		}
	}
	return v, res.StatusCode
}
func (n *Node) epoch(epoch string) error {
	if epoch == "" {
		return errors.New("no epoch")
	}
	return n.DB.Do("epoch", func(t store.Tx) {
		var old string
		t.One("select value from meta where key='hub_epoch'")(&old)
		if old != epoch {
			t.Run("insert or replace into meta values('hub_epoch',?)", epoch)
			t.Run("update outbox set stage='queued',next=0,tries=0 where stage='accepted' and expires>?", n.Now())
			signal(n.wake)
		}
	})
}
func (n *Node) Expire() error {
	now := n.Now()
	return n.DB.Do("expire", func(t store.Tx) {
		var ids []string
		t.Each("select id from inbox where stage='delivered' and expires<=?", func(r *sql.Rows) { var id string; store.Must(r.Scan(&id)); ids = append(ids, id) }, now)
		for _, id := range ids {
			receipt(t, id, "expired", "ttl", now)
		}
		ids = nil
		t.Each("select id from outbox where stage in ('queued','accepted') and expires<=?", func(r *sql.Rows) { var id string; store.Must(r.Scan(&id)); ids = append(ids, id) }, now)
		for _, id := range ids {
			advance(t, id, "expired", "ttl", now)
		}
		t.Run("update inbox set data=json_set(data,'$.body','') where received<=? and json_extract(data,'$.body')<>''", now-604800)
		t.Run("delete from rates where ts<=?", now-3600)
		t.Run("delete from inbox where received<=?", now-2592000)
		t.Run("delete from outbox where created<=?", now-2592000)
		t.Run("delete from meta where key glob 'receipt_failed:*' and json_extract(value,'$.at')<=?", now-2592000)
		t.Run("delete from receipts where created<=?", now-2592000)
	})
}
func delay(tries int) int64 {
	if tries >= 6 {
		return 45 + rand.Int64N(16)
	}
	base := int64(1) << tries
	return min(60, base+rand.Int64N(base/2+1))
}
func (n *Node) push(ctx context.Context) bool {
	now := n.Now()
	var data string
	var exp int64
	var tries int
	// Use the retry index for idle checks. For a due queue, scan in rowid
	// order to stop at the first eligible item without sorting the backlog.
	var due int
	if n.DB.QueryRow("select 1 from outbox where stage='queued' and next<=? limit 1", now).Scan(&due) != nil {
		return false
	}
	e := n.DB.QueryRow("select data,expires,tries from outbox o not indexed where stage='queued' and expires>? and next<=? and not exists(select 1 from outbox f not indexed where f.stage='queued' and f.box=o.box and f.rowid<o.rowid and json_extract(f.data,'$.to')=json_extract(o.data,'$.to')) order by rowid limit 1", now, now).Scan(&data, &exp, &tries)
	if e != nil {
		return false
	}
	m := decode(data)
	m.TTL = exp - now
	v, s := n.call(ctx, "POST", "messages", m)
	if s == 409 {
		n.DB.Log("id_conflict")
	}
	return n.DB.Do("sent", func(t store.Tx) {
		switch {
		case s == 200 && wire.Rank[v.Stage] >= 10:
			advance(t, m.ID, v.Stage, v.Reason, n.Now())
		case s == 400 || s == 404 || s == 409 || s == 413 || s == 403 && (v.Error.Code == "sender_mismatch" || v.Error.Code == "not_recipient"):
			advance(t, m.ID, "refused", v.Error.Code, n.Now())
		default:
			t.Run("update outbox set tries=tries+1,next=? where id=?", n.Now()+delay(tries), m.ID)
		}
	}) == nil && s != 0 && s != 403 && s != 429 && s != 503
}
func (n *Node) flush(ctx context.Context) bool {
	var list []wire.Receipt
	if n.DB.Do("pending", func(t store.Tx) {
		t.Each("select id,stage,reason from receipts where stage!='delivered' order by rowid limit 100", func(r *sql.Rows) {
			var v wire.Receipt
			store.Must(r.Scan(&v.ID, &v.Stage, &v.Reason))
			list = append(list, v)
		})
	}) != nil {
		return false
	}
	if len(list) == 0 {
		return true
	}
	return n.submitReceipts(ctx, list)
}

// Split only explicit item rejections. Retain the entire uncommitted subset
// on auth, transport, protocol or storage failure, including lost replies.
func (n *Node) submitReceipts(ctx context.Context, list []wire.Receipt) bool {
	v, s := n.call(ctx, "POST", "receipts", wire.M{"receipts": list})
	code := v.Error.Code
	rejected := s == 404 && code == "message_missing" || s == 403 && code == "not_recipient" || s == 400 && code == "bad_request"
	if rejected && len(list) > 1 {
		mid := len(list) / 2
		if !n.submitReceipts(ctx, list[:mid]) {
			return false
		}
		return n.submitReceipts(ctx, list[mid:])
	}
	if !rejected && (s != 200 || v.Recorded != len(list)) {
		return false
	}
	return n.DB.Do("flushed", func(t store.Tx) {
		for _, r := range list {
			key := "receipt_failed:" + r.ID + ":" + r.Stage
			if rejected {
				t.Run("insert or ignore into meta values(?,?)", key, wire.JSON(wire.M{"at": n.Now(), "receipt": r, "error": code}))
			} else {
				t.Run("delete from meta where key=?", key)
			}
			t.Run("delete from receipts where id=? and stage=?", r.ID, r.Stage)
		}
	}) == nil
}
func (n *Node) poll(ctx context.Context, wait string) bool {
	v, s := n.call(ctx, "GET", "events?wait="+wait, nil)
	if s != 200 || n.epoch(v.Epoch) != nil {
		return false
	}
	if len(v.Events) == 0 {
		return true
	}
	var seq []int64
	var ids []string
	var refused []wire.Receipt
	if n.DB.Do("receive", func(t store.Tx) {
		for _, ev := range v.Events {
			seq = append(seq, ev.Seq)
			if ev.Kind == "message" && ev.Message != nil {
				m := *ev.Message
				stage := n.receive(t, m, n.Now())
				ids = append(ids, m.ID)
				if stage == "refused" {
					refused = append(refused, wire.Receipt{ID: m.ID, Stage: stage, Reason: "no_such_mailbox"})
				}
			} else {
				advance(t, ev.ID, ev.Stage, ev.Reason, n.Now())
			}
		}
	}) != nil {
		return false
	}
	if len(refused) > 0 {
		if _, s = n.call(ctx, "POST", "receipts", wire.M{"receipts": refused}); s != 200 {
			return false
		}
	}
	if _, s = n.call(ctx, "POST", "acks", wire.M{"seqs": seq}); s != 200 {
		return false
	}
	return n.DB.Do("acked", func(t store.Tx) {
		for _, id := range ids {
			t.Run("delete from receipts where id=? and stage in ('delivered','refused')", id)
		}
	}) == nil
}
func (n *Node) presence(ctx context.Context) bool {
	v, s := n.call(ctx, "GET", "health", nil)
	if s != 200 || n.epoch(v.Epoch) != nil {
		return false
	}
	var boxes []wire.Box
	if n.DB.Do("presence", func(t store.Tx) { boxes = n.boxes(t) }) != nil {
		return false
	}
	if _, s = n.call(ctx, "PUT", "presence", wire.M{"mailboxes": boxes}); s != 200 {
		return false
	}
	return n.directory(ctx)
}
func (n *Node) directory(ctx context.Context) bool {
	v, s := n.call(ctx, "GET", "directory", nil)
	if s != 200 {
		return false
	}
	n.mu.Lock()
	n.peers = v.Nodes
	n.mu.Unlock()
	return true
}
func (n *Node) isPaused() bool { n.mu.Lock(); defer n.mu.Unlock(); return n.paused }

func (n *Node) syncLoop(ctx context.Context, poll bool) {
	failures := 0
	var last int64
	for ctx.Err() == nil {
		var sleep time.Duration
		var change <-chan struct{}
		ok := false
		if poll {
			if !n.isPaused() {
				health, code := n.call(ctx, "GET", "health", nil)
				ok = code == 200 && n.epoch(health.Epoch) == nil && n.poll(ctx, "25")
			}
		} else {
			if n.isPaused() || n.Now()-last >= 30 || last == 0 {
				ok = n.presence(ctx)
				if ok {
					last = n.Now()
				}
			} else {
				ok = n.directory(ctx)
			}
			sleep = 3 * time.Second
			change = n.changed
		}
		if !ok {
			last = 0
			change = nil
			sleep = time.Duration(delay(failures)) * time.Second
			failures++
			if n.isPaused() {
				sleep = 30 * time.Second
			}
		} else {
			failures = 0
		}
		if sleep == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-change:
			last = 0
		case <-time.After(sleep):
		}
	}
}
func (n *Node) Sync(ctx context.Context) {
	if n.Client != nil {
		var wg sync.WaitGroup
		wg.Go(func() { n.syncLoop(ctx, true) })
		wg.Go(func() { n.syncLoop(ctx, false) })
		defer wg.Wait()
	}
	var last, flushAfter int64
	flushFailures := 0
	for ctx.Err() == nil {
		if n.Now() != last {
			n.Expire()
			last = n.Now()
		}
		n.mu.Lock()
		paused := n.paused
		n.mu.Unlock()
		if n.Client != nil && !paused {
			if n.Now() >= flushAfter {
				if n.flush(ctx) {
					flushFailures = 0
				} else {
					flushAfter = n.Now() + delay(flushFailures)
					flushFailures++
				}
			}
			for i := 0; i < 50 && !n.isPaused() && n.push(ctx); i++ {
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-n.wake:
		case <-time.After(250 * time.Millisecond):
		}
	}
}
