//go:build windows

package app

import (
	"github.com/mockctl-hq/mockctl/internal/storage"
)

func startSnapshotSignalListener(stopCh <-chan struct{}, store *storage.MemoryStateStore) {
	// SIGUSR1 is unsupported on Windows OS
}

func startReloadSignalListener(server *HeadlessServer, stopCh <-chan struct{}) {
	// SIGHUP is unsupported on Windows OS
}

func startZeroDowntimeRestartListener(server *HeadlessServer, stopCh <-chan struct{}) {
	// SIGUSR2 is unsupported on Windows OS
}
