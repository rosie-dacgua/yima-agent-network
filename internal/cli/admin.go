package cli

import (
	"errors"
	"fmt"
	"github.com/rosie-dacgua/yima-agent-network/internal/hub"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/store"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
	"github.com/google/uuid"
	"html"
	"io"
	"os"
	"regexp"
	"strings"
)

const exe = "/opt/yima-net/current/yima-net"

func printTemplate(a []string, root string) error {
	if a[0] == "print-launchd" {
		user, role := arg(a, "user"), arg(a, "role")
		if role != "node" && role != "hub" || user == "root" || !regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_.-]*$").MatchString(user) {
			return usage
		}
		fmt.Printf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>local.yima-net.%s</string>
<key>UserName</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>--state-dir</string><string>%s</string><string>%s</string><string>run</string></array>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
<key>ThrottleInterval</key><integer>10</integer>
</dict></plist>
`, role, user, exe, html.EscapeString(root), role)
		return nil
	}
	client := arg(a, "client")
	if client != "codex" && client != "claude" {
		return usage
	}
	for _, v := range a {
		if v == "--hooks" {
			events := wire.M{}
			for name, flag := range map[string]string{"SessionStart": "session-start", "UserPromptSubmit": "user-prompt-submit", "PostToolUse": "post-tool-use", "Stop": "stop"} {
				events[name] = []wire.M{{"hooks": []wire.M{{"type": "command", "command": exe + " --state-dir '" + strings.ReplaceAll(root, "'", "'\\''") + "' hook --agent " + client + " --event " + flag, "timeout": 10}}}}
			}
			fmt.Println(wire.JSON(wire.M{"hooks": events}))
			return nil
		}
	}
	args := []string{"--state-dir", root, "mcp", "--agent", client}
	if client == "claude" {
		fmt.Println(wire.JSON(wire.M{"mcpServers": wire.M{"yima-net": wire.M{"type": "stdio", "command": exe, "args": args}}}))
		return nil
	}
	fmt.Printf("[mcp_servers.yima-net]\ncommand = %q\nargs = %s\nstartup_timeout_sec = 10\ntool_timeout_sec = 60\nenabled_tools = [\"list_peers\",\"send_message\",\"check_inbox\",\"message_status\"]\n", exe, wire.JSON(args))
	return nil
}
func backup(db *store.DB, d string) error {
	dir := d + "/backups"
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if e := identity.Private(dir, true); e != nil {
		return e
	}
	p := dir + "/" + uuid.NewString() + ".db"
	if _, e := db.Exec("vacuum into ?", p); e != nil {
		return e
	}
	if e := os.Chmod(p, 0600); e != nil {
		return e
	}
	fmt.Println(p)
	return nil
}
func restore(d, path string) error {
	if e := identity.Private(path, false); e != nil {
		return e
	}
	src, e := os.Open(path)
	if e != nil {
		return e
	}
	defer src.Close()
	tmp, e := os.CreateTemp(d, "restore-")
	if e != nil {
		return e
	}
	defer tmp.Close()
	size, e := io.Copy(tmp, src)
	if e != nil {
		return e
	}
	if size < 4096 {
		return errors.New("invalid backup")
	}
	if e = tmp.Close(); e != nil {
		return e
	}
	db, e := store.Open(tmp.Name(), hub.Schema, "hub")
	if e != nil {
		return e
	}
	defer db.Close()
	var ok string
	if db.QueryRow("pragma integrity_check").Scan(&ok) != nil || ok != "ok" {
		return errors.New("invalid backup")
	}
	if _, e = db.Exec("update meta set value=? where key='epoch'", uuid.NewString()); e != nil {
		return e
	}
	var busy, frames, copied int
	if e = db.QueryRow("pragma wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &copied); e != nil {
		return e
	}
	if busy != 0 || frames != 0 || copied != 0 {
		return errors.New("restore checkpoint incomplete")
	}
	var mode string
	if e = db.QueryRow("pragma journal_mode=DELETE").Scan(&mode); e != nil {
		return e
	}
	if mode != "delete" {
		return errors.New("restore journal mode")
	}
	if e = db.Close(); e != nil {
		return e
	}
	old := d + "/_待删除/" + uuid.NewString()
	if e = os.MkdirAll(old, 0700); e != nil {
		return e
	}
	var moved []string
	rollback := func() {
		for _, f := range moved {
			os.Rename(old+f, d+f)
		}
	}
	for _, f := range []string{"/db", "/db-wal", "/db-shm"} {
		if e = os.Rename(d+f, old+f); e == nil {
			moved = append(moved, f)
		} else if !os.IsNotExist(e) {
			rollback()
			return e
		}
	}
	if e = os.Rename(tmp.Name(), d+"/db"); e != nil {
		rollback()
		return e
	}
	fmt.Println(old)
	return nil
}
