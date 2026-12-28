//go:build !windows

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

// isForegroundTerminal returns true if stdin is connected to a terminal and
// the current process belongs to the foreground process group of that terminal.
// This prevents background jobs (e.g. `mockctl serve &`) from being suspended
// by SIGTTIN / SIGTTOU when attempting raw mode or reading from stdin.
func isForegroundTerminal() bool {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(uintptr(fd)) {
		return false
	}
	fgPgrp, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil {
		return false
	}
	return fgPgrp == unix.Getpgrp()
}

func watchTerminalResize(ctx context.Context, onResize func(width int)) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGWINCH)
	defer signal.Stop(sigCh)
	for {
		select {
		case <-ctx.Done():
			return
		case <-sigCh:
			if onResize != nil {
				onResize(terminalWidth())
			}
		}
	}
}
