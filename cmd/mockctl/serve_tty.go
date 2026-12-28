package main

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/charmbracelet/x/term"
	"github.com/mockctl-hq/mockctl/internal/app"
)

var (
	ttyRestoreMu sync.Mutex
	ttySaved     *term.State
)

func setupTTYRestore() func() {
	if !isForegroundTerminal() {
		return func() {}
	}
	state, err := term.GetState(os.Stdin.Fd())
	if err != nil {
		return func() {}
	}
	ttyRestoreMu.Lock()
	ttySaved = state
	ttyRestoreMu.Unlock()
	return restoreActiveTTY
}

func restoreActiveTTY() {
	ttyRestoreMu.Lock()
	s := ttySaved
	ttyRestoreMu.Unlock()
	if s != nil {
		_ = term.Restore(os.Stdin.Fd(), s)
	}
}

// recoverTTYPanic restores terminal settings before re-raising an unhandled
// panic, guaranteeing the user's terminal is never left in raw mode.
func recoverTTYPanic(oldState *term.State, restore func()) {
	if oldState != nil {
		_ = term.Restore(os.Stdin.Fd(), oldState)
	}
	if restore != nil {
		restore()
	}
	if r := recover(); r != nil {
		fmt.Fprintf(os.Stderr, "\r\n❌ [TTY Panic] %v\r\n", r)
		panic(r)
	}
}

func runInteractiveTTY(ctx context.Context, server *app.HeadlessServer, opts app.ServeOptions, cancel context.CancelFunc) {
	if !isForegroundTerminal() {
		<-ctx.Done()
		return
	}

	oldState, err := term.MakeRaw(os.Stdin.Fd())
	if err != nil {
		<-ctx.Done()
		return
	}
	defer recoverTTYPanic(oldState, restoreActiveTTY)

	go watchTerminalResize(ctx, func(width int) {
		_ = term.Restore(os.Stdin.Fd(), oldState)
		if out := formatBannerString(opts, server.AssignedPort(), server.Endpoints(), width); out != "" {
			fmt.Print("\033[H\033[2J" + out)
		}
		oldState, _ = term.MakeRaw(os.Stdin.Fd())
	})

	buf := make([]byte, 1)
	helpVisible := false
	for {
		select {
		case <-ctx.Done():
			return
		default:
			n, err := os.Stdin.Read(buf)
			if err != nil || n == 0 {
				<-ctx.Done()
				return
			}
			switch buf[0] {
			case 'q', 3: // 'q' or Ctrl+C
				cancel()
				return
			case 'r', 'R':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				fmt.Print("\r\n🔄 [Reload] Reloading specification...\r\n")
				if err := server.Reload(context.Background()); err != nil {
					fmt.Printf("❌ [Reload Error] %v\r\n", err)
				} else {
					fmt.Print("✨ [Reload Success] Router updated.\r\n")
				}
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			case 'v', 'V':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				if server.ToggleVerbose() {
					fmt.Print("\r\n🔍 [Verbose Mode: ON]\r\n")
				} else {
					fmt.Print("\r\n🔍 [Verbose Mode: OFF]\r\n")
				}
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			case 'd', 'D':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				_, _ = server.DumpStateToStdout()
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			case 's', 'S':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				if err := server.ResetToSeed(context.Background()); err != nil {
					fmt.Printf("\r\n❌ [Reset Error] %v\r\n", err)
				} else {
					fmt.Print("\r\n🧹 [Reset Success] State restored to initial seed.\r\n")
				}
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			case 'c', 'C':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				fmt.Print("\033[H\033[2J")
				printBanner(opts, server.AssignedPort(), server.Endpoints())
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			case 't', 'T':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				fmt.Print("\r\n" + formatRoutesTable(server.Endpoints()))
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			case '?', 'h':
				_ = term.Restore(os.Stdin.Fd(), oldState)
				if helpVisible {
					// Toggle off: clear the overlay and re-render the banner.
					fmt.Print("\033[H\033[2J")
					printBanner(opts, server.AssignedPort(), server.Endpoints())
					helpVisible = false
				} else {
					fmt.Print("\r\n┌──────────────── Keyboard Shortcuts ────────────────┐\r\n")
					fmt.Print("│  r / R  - Hot-reload OpenAPI spec from disk          │\r\n")
					fmt.Print("│  t / T  - Print registered route table to console    │\r\n")
					fmt.Print("│  s / S  - Reset in-memory state & PRNG seed          │\r\n")
					fmt.Print("│  d / D  - Dump in-memory state snapshot to JSON      │\r\n")
					fmt.Print("│  v / V  - Toggle verbose request/response logs       │\r\n")
					fmt.Print("│  c / C  - Clear log screen and re-render banner      │\r\n")
					fmt.Print("│  ? / h  - Toggle this help cheat-sheet               │\r\n")
					fmt.Print("│  q / ^C - Gracefully stop mock server                │\r\n")
					fmt.Print("└──────────────────────────────────────────────────────┘\r\n")
					helpVisible = true
				}
				oldState, _ = term.MakeRaw(os.Stdin.Fd())
			}
		}
	}
}
