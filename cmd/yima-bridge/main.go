// Command yima-bridge exposes only paired MCP tools over loopback HTTP.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/cli"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/mcpserver"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
	"github.com/rosie-dacgua/yima-agent-network/internal/wire"
)

func main() {
	syscall.Umask(0077)
	root := flag.String("root", "", "absolute path containing two dedicated node roots and bearer.sha256")
	listen := flag.String("listen", "127.0.0.1:18444", "IPv4 loopback address")
	team := flag.Bool("team", false, "use private team.json registry instead of the legacy pair")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if run(ctx, *root, *listen, *team) != nil {
		fmt.Fprintln(os.Stderr, "bridge unavailable: check loopback, private files, paired nodes and credentials")
		os.Exit(1)
	}
}

func loopback(s string) bool {
	a, e := netip.ParseAddrPort(s)
	return e == nil && a.Addr() == netip.MustParseAddr("127.0.0.1") && a.Port() != 0
}

func run(ctx context.Context, root, listen string, team bool) error {
	invalid := errors.New("invalid bridge configuration")
	if !loopback(listen) || !filepath.IsAbs(root) || identity.Private(root, true) != nil {
		return invalid
	}
	file := filepath.Join(root, "bearer.sha256")
	if team {
		file = filepath.Join(root, "team.json")
	}
	if identity.Private(file, false) != nil {
		return invalid
	}
	data, e := os.ReadFile(file)
	if e != nil || len(data) > 256<<10 || (!team && len(data) > 132) {
		return invalid
	}
	var members []mcpserver.Member
	names := []string{"grok", "muse"}
	if team {
		if !wire.Decode(data, &members) || mcpserver.ValidateTeam(members) != nil {
			return invalid
		}
		names = nil
		for _, m := range members {
			if m.Digest != "node" {
				names = append(names, m.Name)
			}
		}
	}
	var first cli.Config
	for i, name := range names {
		dir := filepath.Join(root, name, "node")
		if identity.Private(filepath.Dir(dir), true) != nil || identity.Private(dir, true) != nil {
			return invalid
		}
		cfg, e := cli.ConfigAt(dir)
		if e != nil || cfg.Name != name+"-gw" || !loopback(cfg.Hub) || !identity.Pin.MatchString(cfg.Pin) || cfg.Hub == listen {
			return invalid
		}
		if i == 0 {
			first = cfg
		} else if cfg.Hub != first.Hub || cfg.Pin != first.Pin {
			return invalid
		}
	}
	var handler http.Handler
	if team {
		handler, e = mcpserver.TeamBridge(ctx, root, members)
	} else {
		handler, e = mcpserver.Bridge(ctx, root, strings.Fields(string(data)))
	}
	if e != nil {
		return e
	}
	l, e := netguard.Listen(listen)
	if e != nil {
		return e
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 55 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	defer context.AfterFunc(ctx, func() { srv.Close() })()
	e = srv.Serve(l)
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
