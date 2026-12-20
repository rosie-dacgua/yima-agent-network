package mcpserver

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func Host() string {
	for p, i := os.Getppid(), 0; p > 1 && i < 32; i++ {
		k, e := unix.SysctlKinfoProc("kern.proc.pid", p)
		if e != nil {
			return ""
		}
		name := strings.TrimRight(string(k.Proc.P_comm[:]), "\x00")
		if name == "claude" || strings.HasPrefix(name, "claude-") {
			return fmt.Sprintf("%d/%d", p, k.Proc.P_starttime.Nano())
		}
		p = int(k.Eproc.Ppid)
	}
	return ""
}
