package runtime

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

type reqStartCtxKey struct{}

// WithRequestStartTime attaches request entry time for latency telemetry headers.
func WithRequestStartTime(r *http.Request, t time.Time) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), reqStartCtxKey{}, t))
}

func (e *RuntimeEngine) applyObservabilityHeaders(w http.ResponseWriter, r *http.Request) {
	if w.Header().Get("X-Mockctl") == "" {
		w.Header().Set("X-Mockctl", "true")
	}
	if w.Header().Get("X-Mockctl-State") == "" {
		if e.staticMode.Load() {
			w.Header().Set("X-Mockctl-State", "static")
		} else {
			w.Header().Set("X-Mockctl-State", "stateful")
		}
	}
	if start, ok := r.Context().Value(reqStartCtxKey{}).(time.Time); ok && !start.IsZero() {
		w.Header().Set("X-Mockctl-Latency", fmt.Sprintf("%dms", time.Since(start).Milliseconds()))
	}
}

// ServeHTTP makes the RuntimeEngine compatible with net/http routers (like Chi).
// It acts as the wildcard catch-all for mock routes.
