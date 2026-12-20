package netguard

import (
	"net"
	"os"
	"testing"
)

func TestMatchesUID(t *testing.T) {
	for _, tc := range []struct {
		name     string
		peer     uint32
		verified bool
		local    int
		want     bool
	}{
		{"same", 501, true, 501, true},
		{"other", 502, true, 501, false},
		{"root_peer", 0, true, 501, false},
		{"root_local", 501, true, 0, false},
		{"missing_credentials", 0, false, 0, false},
		{"unverified_match", 501, false, 501, false},
		{"no_local_uid", ^uint32(0), true, -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if matchesUID(tc.peer, tc.verified, tc.local) != tc.want {
				t.Fatal("unexpected peer UID decision")
			}
		})
	}
}

func TestSameUserRejectsInvalid(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if SameUser(nil) || SameUser((*net.UnixConn)(nil)) || SameUser(a) {
		t.Fatal("accepted missing or non-Unix connection")
	}
	if _, ok := peerUID(-1); ok {
		t.Fatal("accepted invalid descriptor")
	}
}

func TestSameUserUnix(t *testing.T) {
	d, err := os.MkdirTemp("", "uid")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d)
	path := d + "/s"
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !SameUser(c) || !SameUser(p) {
		t.Fatal("rejected same UID")
	}
	c.Close()
	if SameUser(c) {
		t.Fatal("accepted closed socket")
	}
}
