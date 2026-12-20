package main

import (
	"context"
	"fmt"
	"github.com/rosie-dacgua/yima-agent-network/internal/cli"
	"os"
	"syscall"
)

func main() {
	syscall.Umask(0077)
	if e := cli.Main(context.Background(), os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
