//go:build integration && !windows

package app

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestServe_Lifecycle_POSIX_SIGUSR2_Zero_Downtime_Socket_Handoff(t *testing.T) {
	bin := cliBinary(t)
	// The handoff child runs in its own process group; clean it up explicitly.
	t.Cleanup(func() { _ = exec.Command("pkill", "-f", bin).Run() })

	p := startCLI(t, "serve", writeSpec(t, simpleOrdersSpec), "-p", "0", "-q")
	base := p.waitURL(t)
	if code, ok := tryGet(base + "/orders"); !ok || code != 200 {
		t.Fatalf("server not ready before handoff: ok=%v code=%d", ok, code)
	}

	if err := p.cmd.Process.Signal(syscall.SIGUSR2); err != nil {
		t.Fatalf("send SIGUSR2: %v", err)
	}

	// The handoff child inherits stdout/stderr pipes, so cmd.Wait may stay
	// blocked even after the parent exits; poll the process state instead.
	pid := p.cmd.Process.Pid
	if !waitFor(t, 8*time.Second, func() bool { return syscall.Kill(pid, 0) != nil }) {
		t.Fatal("parent process did not exit after SIGUSR2 handoff")
	}

	if !waitFor(t, 8*time.Second, func() bool {
		code, ok := tryGet(base + "/orders")
		return ok && code == 200
	}) {
		t.Error("expected child process to keep serving the same port after handoff")
	}
}
