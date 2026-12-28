package app

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

type watchedFileMeta struct {
	modTime time.Time
	size    int64
}

// SpecWatcher monitors a root spec and all referenced dependency files for changes.
type SpecWatcher struct {
	canonicalPath string
	dependencies  []string
	fileMeta      map[string]watchedFileMeta
	warnedMissing map[string]bool
	debounce      time.Duration
	pollInterval  time.Duration
	onChange      func()
	stopCh        chan struct{}
	stopOnce      sync.Once
	mu            sync.Mutex
}

// NewSpecWatcher initializes a new multi-file polling file watcher.
func NewSpecWatcher(canonicalPath string, deps []string, debounce time.Duration, onChange func()) *SpecWatcher {
	if debounce <= 0 {
		debounce = 150 * time.Millisecond
	}
	w := &SpecWatcher{
		canonicalPath: canonicalPath,
		dependencies:  deps,
		fileMeta:      make(map[string]watchedFileMeta),
		warnedMissing: make(map[string]bool),
		debounce:      debounce,
		pollInterval:  250 * time.Millisecond,
		onChange:      onChange,
		stopCh:        make(chan struct{}),
	}
	w.recordInitialTimestamps()
	return w
}

func (w *SpecWatcher) recordInitialTimestamps() {
	w.mu.Lock()
	defer w.mu.Unlock()

	if info, err := os.Stat(w.canonicalPath); err == nil {
		w.fileMeta[w.canonicalPath] = watchedFileMeta{modTime: info.ModTime(), size: info.Size()}
	}
	for _, dep := range w.dependencies {
		if info, err := os.Stat(dep); err == nil {
			w.fileMeta[dep] = watchedFileMeta{modTime: info.ModTime(), size: info.Size()}
		}
	}
}

// UpdateDependencies refreshes the list of child schema files being watched.
func (w *SpecWatcher) UpdateDependencies(deps []string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.dependencies = deps
	for _, dep := range deps {
		if _, exists := w.fileMeta[dep]; !exists {
			if info, err := os.Stat(dep); err == nil {
				w.fileMeta[dep] = watchedFileMeta{modTime: info.ModTime(), size: info.Size()}
			}
		}
	}
}

// Start begins polling tracked files for modifications until stopped or context cancelled.
func (w *SpecWatcher) Start(ctx context.Context) {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.stopCh:
			return
		case <-ticker.C:
			if w.checkForChanges() {
				time.Sleep(w.debounce)
				w.updateTimestamps()
				if w.onChange != nil {
					w.onChange()
				}
			}
		}
	}
}

func (w *SpecWatcher) hasFileChanged(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		if !w.warnedMissing[path] {
			w.warnedMissing[path] = true
			_, _ = fmt.Fprintf(os.Stderr, "⚠️  [Watcher Warning] file temporarily unavailable: %s (%v)\n", path, err)
		}
		return false
	}
	delete(w.warnedMissing, path)
	prev, ok := w.fileMeta[path]
	return !ok || info.ModTime().After(prev.modTime) || info.Size() != prev.size
}

func (w *SpecWatcher) checkForChanges() bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.hasFileChanged(w.canonicalPath) {
		return true
	}
	for _, dep := range w.dependencies {
		if w.hasFileChanged(dep) {
			return true
		}
	}
	return false
}

func (w *SpecWatcher) updateTimestamps() {
	w.mu.Lock()
	defer w.mu.Unlock()

	if info, err := os.Stat(w.canonicalPath); err == nil {
		w.fileMeta[w.canonicalPath] = watchedFileMeta{modTime: info.ModTime(), size: info.Size()}
	}
	for _, dep := range w.dependencies {
		if info, err := os.Stat(dep); err == nil {
			w.fileMeta[dep] = watchedFileMeta{modTime: info.ModTime(), size: info.Size()}
		}
	}
}

// Stop cleanly terminates the watcher loop.
func (w *SpecWatcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
}
