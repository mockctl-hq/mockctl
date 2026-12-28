package runtime

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// Phase boundary names recorded during request processing.
const (
	PhaseValidate = "validate" // end of routing, start of request validation
	PhaseDB       = "db"       // end of validation, start of state/handler execution
	PhaseSynth    = "synth"    // start of response synthesis
)

type requestTimingKey struct{}

// RequestTiming records high-resolution phase marks for a single request so
// the W3C Server-Timing middleware can report real measured durations.
type RequestTiming struct {
	mu    sync.Mutex
	start time.Time
	marks map[string]time.Time
}

// WithRequestTiming attaches a fresh timing recorder to the request context.
func WithRequestTiming(r *http.Request) (*http.Request, *RequestTiming) {
	t := &RequestTiming{start: time.Now(), marks: make(map[string]time.Time)}
	return r.WithContext(context.WithValue(r.Context(), requestTimingKey{}, t)), t
}

// MarkRequestPhase records the first occurrence of a phase boundary. Later
// calls with the same phase are ignored.
func MarkRequestPhase(r *http.Request, phase string) {
	if r == nil {
		return
	}
	t, ok := r.Context().Value(requestTimingKey{}).(*RequestTiming)
	if !ok || t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.marks[phase]; !exists {
		t.marks[phase] = time.Now()
	}
}

// Durations computes the measured phase durations as of now. Unmarked phases
// resolve to zero without double-counting time across phases.
func (t *RequestTiming) Durations(now time.Time) (route, validate, db, synth, total time.Duration) {
	if t == nil {
		return 0, 0, 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	total = now.Sub(t.start)
	v, hasV := t.marks[PhaseValidate]
	d, hasD := t.marks[PhaseDB]
	s, hasS := t.marks[PhaseSynth]
	if !hasV && !hasD && !hasS {
		// No engine marks (management/static routes): attribute to routing.
		return total, 0, 0, 0, total
	}

	route = total
	if hasV {
		route = v.Sub(t.start)
	}
	switch {
	case hasV && hasD:
		validate = d.Sub(v)
	case hasV:
		validate = now.Sub(v)
	}
	switch {
	case hasD && hasS:
		db = s.Sub(d)
	case hasD:
		db = now.Sub(d)
	}
	if hasS {
		synth = now.Sub(s)
	}
	return route, validate, db, synth, total
}
