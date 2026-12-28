package runtime

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SetSSEConfig configures the simulated Server-Sent Events stream chunk count and interval.
func (e *RuntimeEngine) SetSSEConfig(count int, interval time.Duration) {
	e.sseCount = count
	e.sseInterval = interval
}

// SetSSEHeartbeat configures the SSE proxy keep-alive comment heartbeat interval.
func (e *RuntimeEngine) SetSSEHeartbeat(d time.Duration) {
	e.sseHeartbeat = d
}

// streamSSE streams structured SSE frames to the client according to RFC 9110 / EventSource standard.
func (e *RuntimeEngine) streamSSE(w http.ResponseWriter, r *http.Request, body any) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	count := e.sseCount
	if count <= 0 {
		count = 5
	}
	interval := e.sseInterval
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	heartbeat := e.sseHeartbeat
	if heartbeat <= 0 {
		heartbeat = 15 * time.Second
	}

	if pref := r.Header.Get("Prefer"); pref != "" {
		for _, part := range strings.Split(pref, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "sse-count=") {
				if c, err := strconv.Atoi(strings.TrimPrefix(part, "sse-count=")); err == nil && c > 0 {
					count = c
				}
			}
			if strings.HasPrefix(part, "sse-interval=") {
				if d, err := time.ParseDuration(strings.TrimPrefix(part, "sse-interval=")); err == nil && d > 0 {
					interval = d
				}
			}
			if strings.HasPrefix(part, "sse-heartbeat=") {
				val := strings.TrimPrefix(part, "sse-heartbeat=")
				if d, err := time.ParseDuration(val); err == nil && d > 0 {
					heartbeat = d
				} else if sec, err := strconv.Atoi(val); err == nil && sec > 0 {
					heartbeat = time.Duration(sec) * time.Second
				}
			}
		}
	}
	if qCount := r.URL.Query().Get("__sse_count"); qCount != "" {
		if c, err := strconv.Atoi(qCount); err == nil && c > 0 {
			count = c
		}
	}
	if qInterval := r.URL.Query().Get("__sse_interval"); qInterval != "" {
		if d, err := time.ParseDuration(qInterval); err == nil && d > 0 {
			interval = d
		}
	}
	if qHb := r.URL.Query().Get("__sse_heartbeat"); qHb != "" {
		if d, err := time.ParseDuration(qHb); err == nil && d > 0 {
			heartbeat = d
		} else if sec, err := strconv.Atoi(qHb); err == nil && sec > 0 {
			heartbeat = time.Duration(sec) * time.Second
		}
	}

	startID := 1
	if lastIDStr := r.Header.Get("Last-Event-ID"); lastIDStr != "" {
		if lid, err := strconv.Atoi(strings.TrimSpace(lastIDStr)); err == nil && lid >= 0 {
			const maxSafeSSEID = 1000000000
			if lid >= maxSafeSSEID {
				lid = maxSafeSSEID - count - 1
			}
			startID = lid + 1
		}
	}

	liveCh, liveUnsub := e.sseHubOrNew().Subscribe(r.URL.Path)
	defer liveUnsub()

	for step := 0; step < count; step++ {
		currentID := startID + step
		stepDeadline := time.Now().Add(interval)
		for {
			remaining := time.Until(stepDeadline)
			if remaining <= 0 {
				break
			}
			waitDur := remaining
			isHeartbeat := false
			if heartbeat > 0 && heartbeat < remaining {
				waitDur = heartbeat
				isHeartbeat = true
			}

			select {
			case <-r.Context().Done():
				return
			case bcast := <-liveCh:
				_, _ = w.Write(bcast)
				flusher.Flush()
			case <-time.After(waitDur):
				if isHeartbeat {
					_, _ = w.Write([]byte(": ping\n\n"))
					flusher.Flush()
				}
			}
		}

		frame := fmt.Sprintf("id: %d\nevent: message\ndata: {\"chunk\": %d, \"delta\": \"Mock stream event %d\"}\n\n", currentID, currentID, currentID)
		_, _ = w.Write([]byte(frame))
		flusher.Flush()
	}

	if strings.Contains(r.Header.Get("Prefer"), "sse-live") || r.URL.Query().Get("__sse_live") == "true" {
		var hbCh <-chan time.Time
		if heartbeat > 0 {
			ticker := time.NewTicker(heartbeat)
			defer ticker.Stop()
			hbCh = ticker.C
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case bcast := <-liveCh:
				_, _ = w.Write(bcast)
				flusher.Flush()
			case <-hbCh:
				_, _ = w.Write([]byte(": ping\n\n"))
				flusher.Flush()
			}
		}
	}

	_, _ = w.Write([]byte("data: [DONE]\n\n"))
	flusher.Flush()
}
