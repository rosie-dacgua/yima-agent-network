package hub

import (
	"crypto/tls"
	"crypto/x509"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"github.com/google/uuid"
	"math/rand/v2"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestA05A07C05C06C08(t *testing.T) {
	d, _ := os.MkdirTemp("/tmp", "yh")
	pin, e := identity.Init(d)
	if e != nil {
		t.Fatal(e)
	}
	c, _ := identity.Load(d)
	db, e := store.Open(d+"/db", Schema, "hub")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	_, e = db.Exec("insert into nodes values('a',?,'active',1),('b','fake','active',1)", pin)
	if e != nil {
		t.Fatal(e)
	}
	h := New(db)
	call := func(method, path, b string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/v1/"+path, strings.NewReader(b))
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{c.Leaf}}
		h.ServeHTTP(w, r)
		return w.Code
	}
	post := func(b string, want int) {
		t.Helper()
		if s := call("POST", "messages", b); s != want {
			t.Fatalf("%d want %d", s, want)
		}
	}
	id := uuid.Must(uuid.NewV7()).String()
	m := wire.Message{V: 1, ID: id, Thread: id, From: wire.Address{Node: "a", Mailbox: "aa"}, To: wire.Address{Node: "b", Mailbox: "bb"}, Origin: "cli", Body: "hi", TTL: 80}
	m.Digest = m.Sum()
	for range 100 {
		post(wire.JSON(m), 200)
	}
	var n int
	db.QueryRow("select count(*) from messages").Scan(&n)
	if n != 1 {
		t.Fatal(n)
	}
	post(strings.TrimSuffix(wire.JSON(m), "}")+",\"evil\":1}", 400)
	post(strings.Replace(wire.JSON(m), "hi", "\xff", 1), 400)
	post(strings.Repeat("x", 65537), 413)
	m.Body = "edited"
	m.Digest = m.Sum()
	post(wire.JSON(m), 409)
	m.From.Node = "b"
	m.Digest = m.Sum()
	post(wire.JSON(m), 403)
	if call("POST", "receipts", wire.JSON(wire.M{"receipts": []wire.Receipt{{ID: id, Stage: "handed"}}})) != 403 || call("POST", "acks", `{"seqs":[1]}`) != 403 {
		t.Fatal("forgery")
	}
	ch := make(chan int, 1)
	go func() { ch <- call("GET", "events?wait=25", "") }()
	for {
		h.mu.Lock()
		ok := len(h.poll) > 0
		h.mu.Unlock()
		if ok {
			break
		}
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	_, e = db.Exec("update nodes set state='revoked' where name='a'")
	if e != nil || <-ch != 403 || time.Since(start) >= time.Second || h.Allowed(pin) || call("GET", "health", "") != 403 {
		t.Fatal("revoke", e)
	}
	e = db.Do("shuffle", func(tx store.Tx) {
		for range 50 {
			tx.Run("update messages set stage='accepted'")
			stages := []string{"handed", "expired", "delivered", "replied", "handed", "replied", "refused"}
			rand.Shuffle(len(stages), func(i, j int) { stages[i], stages[j] = stages[j], stages[i] })
			for _, s := range stages {
				merge(tx, id, "b", s, "", wire.Now())
			}
			if tx.Count("select count(*) from messages where stage='replied' and envelope=''") != 1 {
				t.Fatal("merge")
			}
		}
	})
	if e != nil {
		t.Fatal(e)
	}
}
