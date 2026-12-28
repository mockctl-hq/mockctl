package app

import "github.com/mockctl-hq/mockctl/internal/runtime"

// sseHub returns the engine-scoped SSE broadcast hub for this server
// (Batch 4: was the process-global runtime.GlobalSSEHub). Without an
// engine (direct handler tests) it returns a throwaway hub, which simply
// has no subscribers.
func (s *HeadlessServer) sseHub() *runtime.SSEBroadcastHub {
	if s != nil && s.gateway != nil {
		if eng := s.gateway.DefaultEngine(); eng != nil && eng.SSEHub() != nil {
			return eng.SSEHub()
		}
	}
	return runtime.NewSSEBroadcastHub()
}
