//go:build integration && !windows

package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// ptySession drives the real CLI through a pseudo-terminal so interactive TTY
// hotkeys can be exercised in automated tests.
type ptySession struct {
	t      *testing.T
	master *os.File
	cmd    *exec.Cmd
	mu     sync.Mutex
	out    strings.Builder
	waited chan struct{}
}

// openPTY allocates a master/slave pair via /dev/ptmx.
func openPTY(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("PTY unavailable on this platform: %v", err)
	}
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		_ = master.Close()
		t.Skipf("cannot unlock PTY: %v", err)
	}
	ptn, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		_ = master.Close()
		t.Skipf("cannot resolve PTY number: %v", err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", ptn), os.O_RDWR, 0)
	if err != nil {
		_ = master.Close()
		t.Skipf("cannot open PTY slave: %v", err)
	}
	_ = unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 120, Row: 40})
	return master, slave
}

// startPTY launches the CLI attached to a PTY, optionally as the controlling
// terminal (foreground) or detached (background-job simulation).
func startPTY(t *testing.T, controlling bool, args ...string) *ptySession {
	t.Helper()
	master, slave := openPTY(t)

	cmd := exec.Command(cliBinary(t), args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if controlling {
		cmd.SysProcAttr.Setctty = true
		cmd.SysProcAttr.Ctty = 0
	}
	if err := cmd.Start(); err != nil {
		_ = master.Close()
		_ = slave.Close()
		t.Fatalf("start CLI in PTY: %v", err)
	}
	_ = slave.Close()

	p := &ptySession{t: t, master: master, cmd: cmd, waited: make(chan struct{})}
	go p.readLoop()
	go func() {
		_ = cmd.Wait()
		close(p.waited)
	}()

	t.Cleanup(func() {
		p.send("q")
		select {
		case <-p.waited:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-p.waited
		}
		_ = master.Close()
	})
	return p
}

func (p *ptySession) readLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := p.master.Read(buf)
		if n > 0 {
			chunk := string(buf[:n])
			p.mu.Lock()
			p.out.WriteString(chunk)
			p.mu.Unlock()
			p.respond(chunk)
		}
		if err != nil {
			return
		}
	}
}

// respond answers terminal capability queries like a real terminal.
func (p *ptySession) respond(chunk string) {
	var replies strings.Builder
	if strings.Contains(chunk, "\x1b[6n") {
		replies.WriteString("\x1b[1;1R")
	}
	if strings.Contains(chunk, "\x1b]11;?") {
		replies.WriteString("\x1b]11;rgb:0000/0000/0000\x1b\\")
	}
	if replies.Len() > 0 {
		_, _ = p.master.Write([]byte(replies.String()))
	}
}

func (p *ptySession) send(keys string) { _, _ = p.master.Write([]byte(keys)) }

func (p *ptySession) output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

func (p *ptySession) waitOutput(substr string, timeout time.Duration) bool {
	return waitFor(p.t, timeout, func() bool { return strings.Contains(p.output(), substr) })
}

func (p *ptySession) waitReady() {
	p.t.Helper()
	if !p.waitOutput("http://127.0.0.1:", 10*time.Second) {
		p.t.Fatalf("server did not become ready; output=%q", p.output())
	}
	time.Sleep(150 * time.Millisecond) // allow raw mode to settle
}

func (p *ptySession) alive() bool {
	select {
	case <-p.waited:
		return false
	default:
		return true
	}
}

func TestServe_TTY_ClearScreenHotkey(t *testing.T) {
	p := startPTY(t, true, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q")
	p.waitReady()

	p.send("c")
	if !p.waitOutput("\x1b[H\x1b[2J", 5*time.Second) {
		t.Errorf("expected ANSI screen clear after 'c'; output=%q", p.output())
	}
	if !p.alive() {
		t.Error("process exited after clear hotkey")
	}
}

func TestServe_TTY_HelpOverlayHotkey(t *testing.T) {
	p := startPTY(t, true, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q")
	p.waitReady()

	p.send("?")
	if !p.waitOutput("Keyboard Shortcuts", 5*time.Second) {
		t.Fatalf("expected help overlay after '?'; output=%q", p.output())
	}
	before := len(p.output())
	p.send("?")
	if !waitFor(t, 5*time.Second, func() bool {
		return strings.Contains(p.output()[before:], "\x1b[H\x1b[2J")
	}) {
		t.Errorf("expected help overlay to toggle off on second '?'")
	}
}

func TestServe_TTY_RouteTableHotkey_Display(t *testing.T) {
	p := startPTY(t, true, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q")
	p.waitReady()

	p.send("t")
	if !p.waitOutput("/orders", 5*time.Second) {
		t.Errorf("expected route table with /orders after 't'; output=%q", p.output())
	}
}

func TestServe_TTY_VerboseToggle_Hotkey(t *testing.T) {
	p := startPTY(t, true, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q")
	p.waitReady()

	p.send("v")
	if !p.waitOutput("[Verbose Mode: ON]", 5*time.Second) {
		t.Fatalf("expected verbose ON; output=%q", p.output())
	}
	p.send("v")
	if !p.waitOutput("[Verbose Mode: OFF]", 5*time.Second) {
		t.Errorf("expected verbose OFF; output=%q", p.output())
	}
}

func TestServe_TTY_StateDump_Hotkey(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "state.json")
	p := startPTY(t, true, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q", "--state-file", stateFile)
	p.waitReady()

	p.send("d")
	if !p.waitOutput("state snapshot dumped", 5*time.Second) {
		t.Errorf("expected state dump confirmation; output=%q", p.output())
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Errorf("expected state file written: %v", err)
	}
}

func TestServe_SIGWINCH_TerminalResize(t *testing.T) {
	p := startPTY(t, true, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q")
	p.waitReady()

	if err := p.cmd.Process.Signal(syscall.SIGWINCH); err != nil {
		t.Fatalf("send SIGWINCH: %v", err)
	}
	if !p.waitOutput("\x1b[H\x1b[2J", 5*time.Second) {
		t.Errorf("expected banner re-render after SIGWINCH; output=%q", p.output())
	}
	if !p.alive() {
		t.Error("process terminated on SIGWINCH")
	}
}

func TestServe_BackgroundJob_SIGTTIN_Guard(t *testing.T) {
	// No controlling terminal: the TTY worker must not read stdin and must not
	// be suspended by SIGTTIN.
	p := startPTY(t, false, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0")

	time.Sleep(500 * time.Millisecond)
	if !p.alive() {
		t.Fatalf("background process was suspended or exited; output=%q", p.output())
	}
	if err := p.cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("expected process to remain signalable: %v", err)
	}
}
