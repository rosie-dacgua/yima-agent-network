// Command yima-device serves one isolated device identity. It never listens
// on a public interface and has no remotely callable administration API.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/rosie-dacgua/yima-agent-network/internal/cli"
	"github.com/rosie-dacgua/yima-agent-network/internal/device"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"github.com/rosie-dacgua/yima-agent-network/internal/mcpserver"
	"github.com/rosie-dacgua/yima-agent-network/internal/netguard"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	dir := flag.String("dir", "", "absolute 0700 grant directory")
	endpoint := flag.String("url", "", "external https://host/device/mcp")
	root := flag.String("root", "", "private parent of dedicated dot and test nodes")
	listen := flag.String("listen", "127.0.0.1:39445", "loopback only")
	cert := flag.String("cert", "", "TLS chain PEM")
	key := flag.String("key", "", "private TLS key PEM")
	team := flag.Bool("team90", false, "dedicated 90-day Dot grant for grok, muse and duet only")
	flag.Parse()
	invalid := errors.New("expected private absolute -dir and serve | approve CODE | revoke")
	if !filepath.IsAbs(*dir) || identity.Private(*dir, true) != nil {
		return invalid
	}
	if flag.Arg(0) == "revoke" && flag.NArg() == 1 {
		return device.Revoke(*dir)
	}
	if _, e := netguard.DeviceHTTPS(*endpoint, nil); e != nil {
		return e
	}
	if flag.Arg(0) == "approve" && flag.NArg() == 2 {
		if *team {
			return device.ApproveTeam(*dir, *endpoint, flag.Arg(1), time.Now())
		}
		if e := device.Approve(*dir, *endpoint, flag.Arg(1), time.Now()); e != nil {
			return e
		}
		fmt.Println("dot-gw/dot <-> test-gw/test approved for 15 minutes")
		return nil
	}
	if flag.Arg(0) != "serve" || flag.NArg() != 1 {
		return invalid
	}
	addr, e := netip.ParseAddrPort(*listen)
	if e != nil || addr.Addr().String() != "127.0.0.1" || addr.Port() == 0 || !filepath.IsAbs(*root) || identity.Private(*root, true) != nil || identity.Private(*key, false) != nil {
		return invalid
	}
	pair, e := tls.LoadX509KeyPair(*cert, *key)
	u, _ := url.Parse(*endpoint)
	if e != nil || pair.Leaf == nil || pair.Leaf.VerifyHostname(u.Hostname()) != nil || time.Now().Before(pair.Leaf.NotBefore) || !time.Now().Before(pair.Leaf.NotAfter) {
		return errors.New("invalid TLS certificate or hostname")
	}
	var first cli.Config
	peers := []string{"test"}
	gate := device.NewGate
	if *team {
		peers = []string{"grok", "muse", "duet"}
		gate = device.NewTeamGate
	}
	for i, name := range append([]string{"dot"}, peers...) {
		path := filepath.Join(*root, name, "node")
		if identity.Private(filepath.Dir(path), true) != nil || identity.Private(path, true) != nil {
			return invalid
		}
		cfg, err := cli.ConfigAt(path)
		if err != nil || cfg.Name != name+"-gw" || !identity.Pin.MatchString(cfg.Pin) || i > 0 && (cfg.Pin != first.Pin || cfg.Hub != first.Hub) {
			return errors.New("dedicated node configuration mismatch")
		}
		first = cfg
	}
	token := rand.Text() + rand.Text()
	members := []mcpserver.Member{{Name: "dot", Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Peers: peers}}
	for _, name := range peers {
		members = append(members, mcpserver.Member{Name: name, Digest: "node", Peers: []string{"dot"}})
	}
	bridge, e := mcpserver.TeamBridge(context.Background(), *root, members)
	if e != nil {
		return e
	}
	l, e := netguard.Listen(*listen)
	if e != nil {
		return e
	}
	defer l.Close()
	srv := http.Server{Handler: gate(*dir, *endpoint, token, bridge), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384, ErrorLog: log.New(io.Discard, "", 0)}
	return srv.Serve(tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}))
}
