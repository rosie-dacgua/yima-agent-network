package netguard

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestLinuxNoConnectedPeer(t *testing.T) {
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if _, ok := peerUID(fd); ok {
		t.Fatal("accepted unconnected socket")
	}
}
