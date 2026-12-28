package app

import "github.com/mockctl-hq/mockctl/internal/runtime"

// macroState returns the per-server macro evaluation state (Batch 4),
// lazily creating it for manually constructed servers. In the normal serve
// path this instance is shared with the RuntimeEngine (see serve.go).
func (s *HeadlessServer) macroState() *runtime.MacroState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.macroStateStore == nil {
		s.macroStateStore = runtime.NewMacroState()
	}
	return s.macroStateStore
}
