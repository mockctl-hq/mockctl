package app

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// WebhookDLQEntry captures details of permanently failed webhook deliveries (RFC 6.270).
type WebhookDLQEntry struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	EventName  string    `json:"event_name"`
	TargetURL  string    `json:"target_url"`
	Payload    any       `json:"payload"`
	Attempts   int       `json:"attempts"`
	FinalError string    `json:"final_error"`
	StatusCode int       `json:"status_code"`
	Retrying   bool      `json:"retrying,omitempty"`
}

// WebhookDLQ manages the in-memory circular dead-letter buffer.
type WebhookDLQ struct {
	mu      sync.RWMutex
	entries []WebhookDLQEntry
	maxSize int
	clock   shared.Clock
}

// dlq returns the per-server dead-letter queue, lazily creating it for
// manually constructed servers (Batch 4 isolation: no process-global DLQ).
func (s *HeadlessServer) dlq() *WebhookDLQ {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.webhookDLQ == nil {
		s.webhookDLQ = NewWebhookDLQ(100)
	}
	return s.webhookDLQ
}

// NewWebhookDLQ creates a bounded dead-letter queue retaining at most maxSize entries.
func NewWebhookDLQ(maxSize int) *WebhookDLQ {
	if maxSize <= 0 {
		maxSize = 100
	}
	return &WebhookDLQ{maxSize: maxSize, clock: shared.NewRealClock()}
}

// SetClock injects the clock used for entry timestamps (Batch 6).
func (q *WebhookDLQ) SetClock(c shared.Clock) {
	if c != nil {
		q.clock = c
	}
}

func (q *WebhookDLQ) clockNow() time.Time {
	if q != nil && q.clock != nil {
		return q.clock.Now()
	}
	return time.Now()
}

func (q *WebhookDLQ) Enqueue(target, event string, payload any, status, attempts int, finalErr string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	entry := WebhookDLQEntry{
		ID:         "dlq_" + uuid.New().String()[:8],
		Timestamp:  q.clockNow(),
		EventName:  event,
		TargetURL:  target,
		Payload:    payload,
		Attempts:   attempts,
		FinalError: finalErr,
		StatusCode: status,
	}

	if len(q.entries) >= q.maxSize {
		q.entries = q.entries[1:]
	}
	q.entries = append(q.entries, entry)
}

func (q *WebhookDLQ) List(event, target string, limit int) []WebhookDLQEntry {
	q.mu.RLock()
	defer q.mu.RUnlock()

	var matched []WebhookDLQEntry
	for _, e := range q.entries {
		if event != "" && e.EventName != event {
			continue
		}
		if target != "" && e.TargetURL != target {
			continue
		}
		matched = append(matched, e)
	}
	if limit > 0 && len(matched) > limit {
		matched = matched[len(matched)-limit:]
	}
	if matched == nil {
		return []WebhookDLQEntry{}
	}
	return matched
}

// BeginRetry marks an entry as being redelivered and returns a copy. The entry
// stays visible until the retry outcome is known, so a failed retry can be
// merged back instead of losing its audit history.
func (q *WebhookDLQ) BeginRetry(id string) (WebhookDLQEntry, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for i := range q.entries {
		if q.entries[i].ID != id {
			continue
		}
		if q.entries[i].Retrying {
			return WebhookDLQEntry{}, false
		}
		q.entries[i].Retrying = true
		return q.entries[i], true
	}
	return WebhookDLQEntry{}, false
}

// FinishRetry resolves an in-flight retry: success purges the entry, failure
// keeps it with merged attempts and the latest error.
func (q *WebhookDLQ) FinishRetry(id string, success bool, status, attempts int, errStr string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for i := range q.entries {
		if q.entries[i].ID != id {
			continue
		}
		if success {
			q.entries = append(q.entries[:i], q.entries[i+1:]...)
			return
		}
		q.entries[i].Retrying = false
		q.entries[i].Attempts += attempts
		q.entries[i].StatusCode = status
		if errStr != "" {
			q.entries[i].FinalError = errStr
		}
		return
	}
}

func (q *WebhookDLQ) Clear() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.entries = nil
}

// registerWebhookDLQRoutes mounts Dead-Letter Queue management endpoints (RFC 6.270).
func registerWebhookDLQRoutes(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/webhooks/dlq", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete {
			s.dlq().Clear()
			writeAdminData(w, http.StatusOK, map[string]any{"status": "cleared", "count": 0})
			return
		}
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		eventFilter := r.URL.Query().Get("event")
		targetFilter := r.URL.Query().Get("target_url")
		limit := 0
		if lStr := r.URL.Query().Get("limit"); lStr != "" {
			limit, _ = strconv.Atoi(lStr)
		}

		entries := s.dlq().List(eventFilter, targetFilter, limit)
		writeAdminData(w, http.StatusOK, entries)
	})

	mux.HandleFunc("/__mockctl/webhooks/dlq/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/__mockctl/webhooks/dlq/")
		if !strings.HasSuffix(path, "/retry") {
			writeAdminError(w, http.StatusNotFound, "NOT_FOUND", "DLQ path must end with /<id>/retry")
			return
		}

		id := strings.TrimSuffix(path, "/retry")
		dlq := s.dlq()
		entry, found := dlq.BeginRetry(id)
		if !found {
			writeAdminError(w, http.StatusNotFound, "DLQ_ENTRY_NOT_FOUND", "No DLQ record found with specified ID or a retry is already in progress")
			return
		}

		if s.webhooks != nil {
			go func() {
				res := s.webhooks.deliver(context.Background(), nil, entry.TargetURL, entry.EventName, entry.Payload, "", "", 0)
				dlq.FinishRetry(entry.ID, !res.Aborted && res.Err == "", res.Status, res.Attempts, res.Err)
			}()
		} else {
			dlq.FinishRetry(entry.ID, false, entry.StatusCode, 0, entry.FinalError)
		}

		writeAdminData(w, http.StatusOK, map[string]any{
			"status": "retrying",
			"id":     entry.ID,
			"target": entry.TargetURL,
			"event":  entry.EventName,
		})
	})
}
