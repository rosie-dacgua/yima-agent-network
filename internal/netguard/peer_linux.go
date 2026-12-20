package netguard

import "golang.org/x/sys/unix"

func peerUID(fd int) (uint32, bool) {
	p, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	// A socket with no connected peer can return a placeholder credential.
	if err != nil || p == nil || p.Pid <= 0 || p.Uid == ^uint32(0) {
		return 0, false
	}
	return p.Uid, true
}
