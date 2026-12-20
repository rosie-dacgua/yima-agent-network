// Package store serializes SQLite transactions. DB errors abort the whole
// callback, including any queued acknowledgements. No network I/O in callbacks.
package store

import (
	"database/sql"
	"errors"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
)

type DB struct {
	audit *Audit
	*sql.DB
	Point func(string)
}
type Tx struct{ *sql.Tx }

func Lock(d string) (*os.File, error) {
	f, e := os.OpenFile(d+"/lock", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func Open(path, schema, role string) (*DB, error) {
	if e := identity.Private(path, false); e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	u := url.URL{Scheme: "file", Path: path}
	db, e := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)&_pragma=fullfsync(ON)&_pragma=secure_delete(ON)&_pragma=foreign_keys(ON)&_txlock=immediate")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	fail := func(e error) (*DB, error) { db.Close(); return nil, e }
	var ver, n int
	if e = db.QueryRow("pragma user_version").Scan(&ver); e != nil {
		return fail(e)
	}
	if e = db.QueryRow("select count(*) from sqlite_master where type='table'").Scan(&n); e != nil {
		return fail(e)
	}
	if n != 0 || ver != 0 {
		var v, r string
		if ver != 1 || db.QueryRow("select value from meta where key='schema_version'").Scan(&v) != nil || v != "1" || db.QueryRow("select value from meta where key='role'").Scan(&r) != nil || r != role {
			return fail(errors.New("unsupported schema or role"))
		}
	}
	if e = os.Chmod(path, 0600); e != nil {
		return fail(e)
	}
	if _, e = db.Exec("pragma journal_mode=WAL"); e != nil {
		return fail(e)
	}
	d := &DB{DB: db}
	if n == 0 {
		e = d.Do("init", func(t Tx) {
			t.Run("pragma user_version=1; create table meta(key text primary key,value text);" + schema)
			t.Run("insert into meta values('schema_version','1'),('role',?),('epoch',?)", role, uuid.NewString())
		})
		if e != nil {
			return fail(e)
		}
	}
	return d, nil
}
func Must(e error) {
	if e != nil {
		panic(e)
	}
}
func (d *DB) Do(label string, fn func(Tx)) (err error) {
	tx, e := d.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	defer func() {
		if r := recover(); r != nil {
			if x, ok := r.(error); ok {
				err = x
			} else {
				panic(r)
			}
		}
	}()
	fn(Tx{tx})
	if d.Point != nil {
		d.Point(label + ".before")
	}
	err = tx.Commit()
	if err == nil {
		d.Log(label)
	} else {
		d.Log("storage_error")
	}
	if err == nil && d.Point != nil {
		d.Point(label + ".after")
	}
	return
}
func (t Tx) Run(q string, a ...any) int64 {
	r, e := t.Exec(q, a...)
	Must(e)
	n, e := r.RowsAffected()
	Must(e)
	return n
}
func (t Tx) One(q string, a ...any) func(...any) bool {
	return func(out ...any) bool {
		e := t.QueryRow(q, a...).Scan(out...)
		if e == sql.ErrNoRows {
			return false
		}
		Must(e)
		return true
	}
}
func (t Tx) Count(q string, a ...any) int64 { var n int64; t.One(q, a...)(&n); return n }
func (t Tx) Each(q string, fn func(*sql.Rows), a ...any) {
	r, e := t.Query(q, a...)
	Must(e)
	defer r.Close()
	for r.Next() {
		fn(r)
	}
	Must(r.Err())
}
