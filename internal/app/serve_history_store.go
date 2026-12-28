package app

import "github.com/mockctl-hq/mockctl/internal/runtime"

// history returns the per-server audit-trail store (Batch 4), lazily
// creating it for manually constructed servers. In the normal serve path
// this instance is shared with the RuntimeEngine (see serve.go).
func (s *HeadlessServer) history() *runtime.HistoryStore {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.historyStore == nil {
		s.historyStore = runtime.NewHistoryStore()
	}
	return s.historyStore
}
