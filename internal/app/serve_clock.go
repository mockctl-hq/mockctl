package app

import (
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// clockOrReal returns the server's injected clock, falling back to a real
// clock for manually constructed servers in tests (Batch 6, PKS-029 §3.3).
func (s *HeadlessServer) clockOrReal() shared.Clock {
	if s != nil && s.clock != nil {
		return s.clock
	}
	return shared.NewRealClock()
}

// now returns the current time from the server's injected clock.
func (s *HeadlessServer) now() time.Time {
	return s.clockOrReal().Now()
}
