package netguard

import "golang.org/x/sys/unix"

func peerUID(fd int) (uint32, bool) {
	p, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil || p == nil {
		return 0, false
	}
	return p.Uid, true
}
