package cli

import (
	"context"
	"errors"
	"fmt"
	"github.com/rosie-dacgua/yima-agent-network/internal/hook"
	"github.com/rosie-dacgua/yima-agent-network/internal/hub"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/mcpserver"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/node"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Name, Hub, Pin string
	Listen         []string
}

var usage = errors.New("invalid arguments, see docs/OPERATIONS.md")

func arg(a []string, k string) string {
	for i, v := range a {
		if v == "--"+k && i+1 < len(a) {
			return a[i+1]
		}
	}
	return ""
}
func ConfigAt(d string) (Config, error) {
	var cfg Config
	if e := identity.Private(d+"/config.json", false); e != nil {
		return cfg, e
	}
	b, e := os.ReadFile(d + "/config.json")
	if e != nil {
		return cfg, e
	}
	if !wire.Decode(b, &cfg) {
		return cfg, usage
	}
	return cfg, nil
}

var Version = "1.0.0"

func Main(ctx context.Context, a []string) error {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".yima-agent-network")
	for i, v := range a {
		if v == "--" {
			break
		}
		if v == "--state-dir" && i+1 < len(a) {
			root = a[i+1]
			a = append(a[:i], a[i+2:]...)
			break
		}
	}
	if !filepath.IsAbs(root) || len(a) == 0 {
		return usage
	}
	root = filepath.Clean(root)
	nd := root + "/node"
	sock := nd + "/sock"
	agent := arg(a, "agent")
	box := arg(a, "mailbox")
	switch a[0] {
	case "print-config", "print-launchd":
		return printTemplate(a, root)
	case "hook":
		hook.Run(ctx, sock, agent, arg(a, "event"), os.Stdin, os.Stdout)
		return nil
	case "version":
		fmt.Println("yima-net", Version)
		return nil
	case "mcp":
		if agent != "codex" && agent != "claude" || box == "terminal" || box != "" && !wire.Name.MatchString(box) {
			return usage
		}
		return mcpserver.Run(ctx, sock, agent, box, os.Stdin, os.Stdout)
	case "hub", "node":
		if len(a) < 2 {
			return usage
		}
		role := a[0]
		d := root + "/" + role
		schema := hub.Schema
		if role == "node" {
			schema = node.Schema
		}
		if a[1] == "init" {
			cfg := Config{}
			if role == "node" {
				cfg.Name = arg(a, "name")
				if !wire.Name.MatchString(cfg.Name) || len(sock) > 103 {
					return usage
				}
			} else {
				loop := false
				for i, v := range a {
					if v == "--listen" && i+1 < len(a) {
						addr := a[i+1]
						if !netguard.Allowed(addr) {
							return netguard.Denied
						}
						if strings.HasPrefix(addr, "127.0.0.1:") {
							loop = true
						}
						cfg.Listen = append(cfg.Listen, addr)
					}
				}
				if !loop {
					cfg.Listen = append(cfg.Listen, "127.0.0.1:17443")
				}
			}
			if e := os.MkdirAll(root, 0700); e != nil {
				return e
			}
			if e := identity.Private(root, true); e != nil {
				return e
			}
			pin, e := identity.Init(d)
			if e != nil {
				return e
			}
			if e = identity.Create(d+"/config.json", []byte(wire.JSON(cfg))); e != nil {
				return e
			}
			db, e := store.Open(d+"/db", schema, role)
			if e != nil {
				return e
			}
			db.Close()
			fmt.Println(pin)
			return nil
		}
		if e := identity.Private(root, true); e != nil {
			return e
		}
		cert, e := identity.Load(d)
		if e != nil {
			return e
		}
		cfg, e := ConfigAt(d)
		if e != nil {
			return e
		}
		if a[1] == "run" || a[1] == "pair" || a[1] == "restore" {
			lock, e := store.Lock(d)
			if e != nil {
				return e
			}
			defer lock.Close()
		}
		if role == "hub" && a[1] == "restore" && len(a) == 3 {
			return restore(d, a[2])
		}
		if role == "node" && a[1] == "pair" {
			cfg.Hub = arg(a, "hub")
			cfg.Pin = arg(a, "fingerprint")
			if !netguard.Allowed(cfg.Hub) || !identity.Pin.MatchString(cfg.Pin) {
				return usage
			}
			tmp, e := os.CreateTemp(d, "pair-")
			if e != nil {
				return e
			}
			defer tmp.Close()
			if _, e = tmp.WriteString(wire.JSON(cfg)); e != nil {
				return e
			}
			if e = tmp.Sync(); e != nil {
				return e
			}
			return os.Rename(tmp.Name(), d+"/config.json")
		}
		db, e := store.Open(d+"/db", schema, role)
		if e != nil {
			return e
		}
		defer db.Close()
		if role == "hub" && a[1] == "backup" {
			return backup(db, d)
		}
		if a[1] == "run" {
			db.EnableAudit(d)
			if role == "hub" {
				return hub.New(db).Run(ctx, cert, cfg.Listen)
			}
			if !wire.Name.MatchString(cfg.Name) {
				return usage
			}
			n := node.New(db, cfg.Name)
			if cfg.Hub != "" {
				if !netguard.Allowed(cfg.Hub) || !identity.Pin.MatchString(cfg.Pin) {
					return usage
				}
				n.Client = netguard.Hub(cfg.Hub, cfg.Pin, cert)
				n.URL = "https://" + cfg.Hub
			}
			return n.Run(ctx, nd)
		}
		if role == "hub" && a[1] == "node" && len(a) > 2 {
			switch a[2] {
			case "add":
				name, pin := arg(a, "name"), arg(a, "fingerprint")
				if !wire.Name.MatchString(name) || !identity.Pin.MatchString(pin) {
					return usage
				}
				_, e = db.Exec("insert into nodes values(?,?,'active',?) on conflict(name) do update set spki=excluded.spki,state='active',added=excluded.added where state='revoked'", name, pin, wire.Now())
				if e != nil {
					return e
				}
				var p string
				if db.QueryRow("select spki from nodes where name=?", name).Scan(&p) != nil || p != pin {
					return errors.New("name in use")
				}
				return nil
			case "list":
				rows, e := db.Query("select name,spki,state from nodes order by name")
				if e != nil {
					return e
				}
				defer rows.Close()
				for rows.Next() {
					var n, p, s string
					if e = rows.Scan(&n, &p, &s); e != nil {
						return e
					}
					fmt.Println(n, p, s)
				}
				return rows.Err()
			case "revoke":
				if len(a) != 4 {
					return usage
				}
				res, e := db.Exec("update nodes set state='revoked' where name=?", a[3])
				if e != nil {
					return e
				}
				if k, _ := res.RowsAffected(); k == 0 {
					return errors.New("unknown_node")
				}
				return nil
			}
		}
		return usage
	}
	r := node.Request{Agent: "cli"}
	switch a[0] {
	case "doctor":
		r.Op = "doctor"
	case "peers":
		r.Op = "directory"
		r.Args.Offline = true
	case "send":
		if len(a) < 4 || a[1] != "--to" {
			return usage
		}
		r.Op = "message.send"
		r.Args.To = a[2]
		rest := a[3:]
		if rest[0] == "--idempotency-key" {
			if len(rest) < 3 || rest[1] == "" {
				return usage
			}
			r.Args.Key = rest[1]
			rest = rest[2:]
		}
		if rest[0] == "--" {
			rest = rest[1:]
		} else if strings.HasPrefix(rest[0], "--") {
			return usage
		}
		if len(rest) != 1 || rest[0] == "" {
			return usage
		}
		r.Args.Message = rest[0]
	case "inbox":
		r.Op = "inbox.lease"
	case "status":
		r.Op = "message.status"
		r.Args.IDs = a[1:]
	case "mailbox":
		if len(a) < 4 {
			return usage
		}
		switch a[1] {
		case "rename":
			r.Op = "mailbox.rename"
			r.Box = a[2]
			r.Target = a[3]
		case "bind":
			r.Op = "mailbox.bind"
			r.Agent = agent
			r.SID = arg(a, "session")
			r.Target = box
		default:
			return usage
		}
	default:
		return usage
	}
	c := netguard.Local(sock)
	v := mcpserver.Call(ctx, c, r)
	l, _ := v["lease_id"].(string)
	delete(v, "lease_id")
	if _, e := fmt.Println(terminalJSON(v)); e != nil {
		return e
	}
	if l != "" {
		mcpserver.Call(ctx, c, node.Request{Op: "inbox.confirm", Lease: l})
	}
	if v["error"] != nil {
		return errors.New("operation failed")
	}
	return nil
}

func terminalJSON(v any) string {
	var out strings.Builder
	for _, r := range wire.JSON(v) {
		if r >= 0x7f && r <= 0x9f {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}
