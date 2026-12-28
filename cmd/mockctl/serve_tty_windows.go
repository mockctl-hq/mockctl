//go:build windows

package main

import (
	"context"
	"os"

	"github.com/charmbracelet/x/term"
)

// isForegroundTerminal returns true if stdin is connected to a terminal on Windows.
func isForegroundTerminal() bool {
	return term.IsTerminal(os.Stdin.Fd())
}

func watchTerminalResize(ctx context.Context, _ func(width int)) {
	<-ctx.Done()
}
