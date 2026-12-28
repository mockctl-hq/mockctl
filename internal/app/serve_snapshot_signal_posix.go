//go:build !windows

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/mockctl-hq/mockctl/internal/storage"
)

func startSnapshotSignalListener(stopCh <-chan struct{}, store *storage.MemoryStateStore) {
	if store == nil {
		return
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGUSR1)

	go func() {
		defer signal.Stop(sigCh)
		for {
			select {
			case <-stopCh:
				return
			case <-sigCh:
				if path, err := DumpSnapshot(store, ""); err == nil {
					_, _ = fmt.Fprintf(os.Stderr, "📸 [SIGUSR1] Snapshot exported to %s\n", path)
				}
			}
		}
	}()
}

func startReloadSignalListener(server *HeadlessServer, stopCh <-chan struct{}) {
	if server == nil {
		return
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGHUP)

	go func() {
		defer signal.Stop(sigCh)
		for {
			select {
			case <-stopCh:
				return
			case <-sigCh:
				_, _ = fmt.Fprintf(os.Stderr, "🔄 [SIGHUP] Reloading OpenAPI specification...\n")
				if err := server.Reload(context.Background()); err != nil {
					_, _ = fmt.Fprintf(os.Stderr, "❌ [SIGHUP] Reload failed: %v\n", err)
				}
			}
		}
	}()
}

func startZeroDowntimeRestartListener(server *HeadlessServer, stopCh <-chan struct{}) {
	if server == nil {
		return
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGUSR2)

	go func() {
		defer signal.Stop(sigCh)
		for {
			select {
			case <-stopCh:
				return
			case <-sigCh:
				forkAndExecChild(server)
			}
		}
	}()
}

func forkAndExecChild(server *HeadlessServer) {
	if server.listener == nil {
		return
	}
	type filer interface {
		File() (*os.File, error)
	}
	f, ok := server.listener.(filer)
	if !ok {
		return
	}
	listenerFile, err := f.File()
	if err != nil {
		return
	}
	defer func() { _ = listenerFile.Close() }()

	cmd := exec.CommandContext(context.Background(), os.Args[0], os.Args[1:]...) // #nosec G204,G702 -- re-executes this binary with its own argv
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.ExtraFiles = []*os.File{listenerFile}
	cmd.Env = append(os.Environ(), "MOCKCTL_FD=3")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		return
	}

	go func() {
		time.Sleep(1 * time.Second)
		_ = server.Shutdown(context.Background())
		os.Exit(0)
	}()
}
