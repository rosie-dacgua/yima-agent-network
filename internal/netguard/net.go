package netguard

import (
	"context"
	"crypto/tls"
	"errors"
	"github.com/rosie-dacgua/yima-agent-network/internal/identity"
	"net"
	"net/http"
	"net/netip"
	"os"
	"syscall"
	"time"
)

var Denied = errors.New("address denied")
var Mismatch = errors.New("fingerprint mismatch")

func Allowed(s string) bool {
	p, e := netip.ParseAddrPort(s)
	a := p.Addr()
	return e == nil && p.Port() > 0 && a.Zone() == "" && !a.Is4In6() && (a.IsPrivate() || a.IsLoopback())
}
func Listen(s string) (net.Listener, error) {
	if !Allowed(s) {
		return nil, Denied
	}
	return net.Listen("tcp", s)
}
func TLS(c tls.Certificate, accept func(string) bool) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true, Certificates: []tls.Certificate{c}, ClientAuth: tls.RequireAnyClientCert, VerifyConnection: func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) != 1 || !accept(identity.Finger(s.PeerCertificates[0])) {
			return Mismatch
		}
		return nil
	}}
}
func client(t *http.Transport) *http.Client {
	return &http.Client{Transport: t, Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func Hub(addr, pin string, c tls.Certificate) *http.Client {
	tc := &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true, Certificates: []tls.Certificate{c}, InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) != 1 || identity.Finger(s.PeerCertificates[0]) != pin {
			return Mismatch
		}
		return nil
	}}
	return client(&http.Transport{Proxy: nil, TLSClientConfig: tc, IdleConnTimeout: 60 * time.Second, DialContext: func(ctx context.Context, n, a string) (net.Conn, error) {
		if a != addr || !Allowed(a) {
			return nil, Denied
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}})
}
func SameUser(c net.Conn) bool {
	u, ok := c.(*net.UnixConn)
	if !ok || u == nil {
		return false
	}
	r, e := u.SyscallConn()
	if e != nil {
		return false
	}
	valid := false
	e = r.Control(func(fd uintptr) {
		uid, ok := peerUID(int(fd))
		valid = matchesUID(uid, ok, os.Getuid())
	})
	return e == nil && valid
}

func matchesUID(peer uint32, verified bool, local int) bool {
	return verified && local >= 0 && uint64(peer) == uint64(local)
}

type localListener struct{ net.Listener }

func (l localListener) Accept() (net.Conn, error) {
	for {
		c, e := l.Listener.Accept()
		if e != nil || SameUser(c) {
			return c, e
		}
		c.Close()
	}
}
func Socket(p string) (net.Listener, error) {
	if f, e := os.Lstat(p); e == nil {
		if f.Mode()&os.ModeSocket == 0 || int(f.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			return nil, Denied
		}
		if e = os.Remove(p); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	l, e := net.Listen("unix", p)
	if e != nil {
		return nil, e
	}
	if e = os.Chmod(p, 0600); e != nil {
		l.Close()
		return nil, e
	}
	return localListener{l}, nil
}
func Local(p string) *http.Client {
	c := client(&http.Transport{Proxy: nil, DialContext: func(ctx context.Context, n, a string) (net.Conn, error) {
		c, e := (&net.Dialer{}).DialContext(ctx, "unix", p)
		if e == nil && !SameUser(c) {
			c.Close()
			return nil, Denied
		}
		return c, e
	}})
	c.Timeout = 50 * time.Second
	return c
}
