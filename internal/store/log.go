package store

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// Audit accepts only internal status tokens, never user input or SQL errors.
type Audit struct {
	mu    sync.Mutex
	dir   string
	index int
}

func (d *DB) EnableAudit(dir string) {
	a := &Audit{dir: dir}
	x, e := os.Stat(dir + "/status.0.log")
	y, f := os.Stat(dir + "/status.1.log")
	if f == nil && (e != nil || y.ModTime().After(x.ModTime())) {
		a.index = 1
	}
	d.audit = a
	a.write("started")
}
func (a *Audit) write(label string) {
	if a == nil {
		return
	}
	switch label {
	case "started", "message.send", "inbox.confirm", "receive", "sent", "acked", "POST /v1/messages", "POST /v1/acks", "POST /v1/receipts", "id_conflict", "storage_error", "bind_failed":
	default:
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p := func() string { return fmt.Sprintf("%s/status.%d.log", a.dir, a.index) }
	line := fmt.Sprintf("%d %s\n", time.Now().Unix(), label)
	flags := os.O_APPEND
	if f, e := os.Stat(p()); e == nil && f.Size()+int64(len(line)) > 10<<20 {
		a.index = 1 - a.index
		flags = os.O_TRUNC
	}
	file, e := os.OpenFile(p(), os.O_CREATE|os.O_WRONLY|flags, 0600)
	if e != nil {
		return
	}
	defer file.Close()
	file.WriteString(line)
}
func (d *DB) Log(label string) { d.audit.write(label) }
