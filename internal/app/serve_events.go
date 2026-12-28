package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/mockctl-hq/mockctl/internal/runtime"
)

// (per-server SSE semaphore is created in registerSSEEventsRoute — Batch 4)

// registerSSEEventsRoute registers GET /__mockctl/events and POST /__mockctl/events/broadcast (RFC 6.192, 6.269).
func registerSSEEventsRoute(mux *http.ServeMux, s *HeadlessServer) {
	// Per-server semaphore (Batch 4): at most 5 concurrent SSE streams for THIS server.
	headlessSSESemaphore := make(chan struct{}, 5)
	mux.HandleFunc("/__mockctl/events/broadcast", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}

		route := r.URL.Query().Get("route")
		if route == "" {
			route = r.URL.Query().Get("path")
		}
		if route == "" {
			writeAdminError(w, http.StatusBadRequest, "MISSING_ROUTE", "Query parameter 'route' is required")
			return
		}

		event := r.URL.Query().Get("event")
		dataStr := ""

		bodyBytes, err := io.ReadAll(r.Body)
		if err == nil && len(bodyBytes) > 0 {
			var payload map[string]any
			dec := json.NewDecoder(bytes.NewReader(bodyBytes))
			dec.UseNumber()
			if dec.Decode(&payload) == nil {
				if ev, ok := payload["event"].(string); ok && ev != "" && event == "" {
					event = ev
				}
				if d, exists := payload["data"]; exists {
					dBytes, _ := json.Marshal(d)
					dataStr = string(dBytes)
				} else {
					dataStr = string(bodyBytes)
				}
			} else {
				dataStr = string(bodyBytes)
			}
		}

		if dataStr == "" {
			dataStr = `{"timestamp":"` + time.Now().Format(time.RFC3339) + `"}`
		}
		if event == "" {
			event = "message"
		}

		sentCount := s.sseHub().Broadcast(route, event, dataStr)
		writeAdminData(w, http.StatusOK, map[string]any{
			"status":      "broadcasted",
			"route":       route,
			"event":       event,
			"subscribers": sentCount,
		})
	})

	mux.HandleFunc("/__mockctl/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		f, ok := w.(http.Flusher)
		if !ok {
			writeAdminError(w, http.StatusInternalServerError, "STREAMING_UNSUPPORTED", "Streaming is not supported by this connection")
			return
		}

		select {
		case headlessSSESemaphore <- struct{}{}:
			defer func() { <-headlessSSESemaphore }()
		default:
			w.Header().Set("Retry-After", "1")
			writeAdminError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Maximum concurrent SSE connections reached")
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("X-Accel-Buffering", "no")
		// Access-Control-Allow-Origin is set centrally by adminCorsMiddleware (V8-027-01).
		r.Header.Del("Accept-Encoding")
		f.Flush()

		if s.eventBroker == nil {
			return
		}

		ch := s.eventBroker.SubscribeJSON(runtime.FilterOptions{})
		if ch == nil {
			return
		}
		defer func() {
			s.eventBroker.UnsubscribeJSON(ch)
			for msg := range ch {
				if msg.Payload != nil {
					msg.Payload.Decref()
				}
			}
		}()

		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := w.Write([]byte("event: heartbeat\ndata: {}\n\n")); err != nil {
					return
				}
				f.Flush()
			case msg, ok := <-ch:
				if !ok {
					return
				}
				eventType := msg.Event.EventType()
				_, _ = w.Write([]byte("event: " + eventType + "\ndata: {\"success\":true,\"data\":"))
				if msg.Payload != nil {
					_, _ = w.Write(msg.Payload.Buffer.Bytes())
				} else {
					b, _ := json.Marshal(msg.Event)
					_, _ = w.Write(b)
				}
				_, _ = w.Write([]byte("}\n\n"))
				f.Flush()
				if msg.Payload != nil {
					// This subscriber owns one ref per delivered message.
					msg.Payload.Decref()
				}
			}
		}
	})
}
