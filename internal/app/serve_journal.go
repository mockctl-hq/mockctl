package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/project"
)

const (
	maxJournalCapacity = 1000
	maxLoggedBodyBytes = 4096
)

// JournalResponseTelemetry captures response metadata for automated assertion suites (RFC 6.137).
type JournalResponseTelemetry struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers,omitempty"`
	Body    string              `json:"body,omitempty"`
}

// RequestJournalEntry represents a snapshot of an HTTP transaction.
type RequestJournalEntry struct {
	ID          string                    `json:"id"`
	Session     string                    `json:"session,omitempty"`
	Method      string                    `json:"method"`
	Path        string                    `json:"path"`
	OperationID string                    `json:"operation_id,omitempty"`
	Summary     string                    `json:"summary,omitempty"`
	Query       map[string][]string       `json:"query,omitempty"`
	Headers     map[string][]string       `json:"headers,omitempty"`
	Body        string                    `json:"body,omitempty"`
	Timestamp   time.Time                 `json:"timestamp"`
	StatusCode  int                       `json:"status_code"`
	DurationMs  int64                     `json:"duration_ms"`
	Response    *JournalResponseTelemetry `json:"response,omitempty"`
}

type journalNotifier struct {
	predicate func(RequestJournalEntry) bool
	ch        chan RequestJournalEntry
}

// RequestJournal stores in-memory historical requests for test verification.
type RequestJournal struct {
	mu        sync.RWMutex
	capacity  int
	entries   []RequestJournalEntry
	notifiers []*journalNotifier
}

// NewRequestJournal creates a new request journal with default 1000 capacity.
func NewRequestJournal() *RequestJournal {
	return &RequestJournal{
		capacity: maxJournalCapacity,
		entries:  make([]RequestJournalEntry, 0, 100),
	}
}

// Record saves an entry to the circular log and notifies matching listeners.
func (j *RequestJournal) Record(entry RequestJournalEntry) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()

	if len(j.entries) >= j.capacity {
		j.entries = j.entries[1:]
	}
	j.entries = append(j.entries, entry)

	// Notify active waiters
	var remaining []*journalNotifier
	for _, n := range j.notifiers {
		if n.predicate(entry) {
			select {
			case n.ch <- entry:
			default:
			}
		} else {
			remaining = append(remaining, n)
		}
	}
	j.notifiers = remaining
}

// List returns recorded journal entries matching the optional filters. A
// non-empty session restricts results to that tenant partition.
func (j *RequestJournal) List(session string, limit int, method string, pathPrefix string) []RequestJournalEntry {
	if j == nil {
		return nil
	}
	j.mu.RLock()
	defer j.mu.RUnlock()

	var result []RequestJournalEntry
	for i := len(j.entries) - 1; i >= 0; i-- {
		e := j.entries[i]
		if session != "" && e.Session != session {
			continue
		}
		if method != "" && !strings.EqualFold(e.Method, method) {
			continue
		}
		if pathPrefix != "" && !strings.HasPrefix(e.Path, pathPrefix) {
			continue
		}
		result = append(result, e)
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	return result
}

// Clear flushes all recorded requests from memory.
func (j *RequestJournal) Clear() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = make([]RequestJournalEntry, 0, 100)
}

// ClearSession flushes entries belonging to one tenant session and returns
// how many were removed, leaving other sessions untouched.
func (j *RequestJournal) ClearSession(session string) int {
	if j == nil || session == "" {
		return 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	kept := make([]RequestJournalEntry, 0, len(j.entries))
	cleared := 0
	for _, e := range j.entries {
		if e.Session == session {
			cleared++
			continue
		}
		kept = append(kept, e)
	}
	j.entries = kept
	return cleared
}

// Count returns the current number of journaled entries.
func (j *RequestJournal) Count() int {
	if j == nil {
		return 0
	}
	j.mu.RLock()
	defer j.mu.RUnlock()
	return len(j.entries)
}

// WaitForRequest blocks until an incoming request matches the predicate or timeout expires.
func (j *RequestJournal) WaitForRequest(ctx context.Context, predicate func(RequestJournalEntry) bool, timeout time.Duration) (RequestJournalEntry, error) {
	if j == nil {
		return RequestJournalEntry{}, errors.New("journal is nil")
	}

	// 1. Check existing entries first
	j.mu.RLock()
	for i := len(j.entries) - 1; i >= 0; i-- {
		if predicate(j.entries[i]) {
			match := j.entries[i]
			j.mu.RUnlock()
			return match, nil
		}
	}
	j.mu.RUnlock()

	// 2. Subscribe to future entries
	ch := make(chan RequestJournalEntry, 1)
	notifier := &journalNotifier{predicate: predicate, ch: ch}

	j.mu.Lock()
	j.notifiers = append(j.notifiers, notifier)
	j.mu.Unlock()

	select {
	case entry := <-ch:
		return entry, nil
	case <-time.After(timeout):
		j.removeNotifier(notifier)
		return RequestJournalEntry{}, errors.New("timeout waiting for matching request")
	case <-ctx.Done():
		j.removeNotifier(notifier)
		return RequestJournalEntry{}, ctx.Err()
	}
}

func (j *RequestJournal) removeNotifier(target *journalNotifier) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var remaining []*journalNotifier
	for _, n := range j.notifiers {
		if n != target {
			remaining = append(remaining, n)
		}
	}
	j.notifiers = remaining
}

func journalMiddlewareWithEndpoints(journal *RequestJournal, endpoints []project.EndpointHandler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if journal == nil || (r.Method == http.MethodDelete && r.URL.Path == "/__mockctl/requests") {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			session := resolveSessionID(r)

			var bodyStr string
			if r.Body != nil {
				buf, readErr := io.ReadAll(io.LimitReader(r.Body, maxLoggedBodyBytes+1))
				if writePayloadTooLargeIfMaxBytes(w, r, readErr) {
					return
				}
				if len(buf) > maxLoggedBodyBytes {
					bodyStr = string(buf[:maxLoggedBodyBytes]) + " [truncated]"
				} else {
					bodyStr = string(buf)
				}
				// Rewind request body seamlessly via MultiReader so downstream readers see full streams >4KB
				r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), r.Body))
			}

			// Capture status code
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			duration := time.Since(start).Milliseconds()

			sanitizedHeaders := maskHeaderValues(r.Header, false)
			respHeaders := make(map[string][]string)
			for k, v := range rec.Header() {
				respHeaders[k] = v
			}
			opID, summary := findEndpointMeta(endpoints, r.Method, r.URL.Path)

			journal.Record(RequestJournalEntry{
				ID:          uuid.NewString(),
				Session:     session,
				Method:      r.Method,
				Path:        r.URL.Path,
				OperationID: opID,
				Summary:     summary,
				Query:       maskQueryValues(r.URL.Query()),
				Headers:     sanitizedHeaders,
				Body:        bodyStr,
				Timestamp:   start.UTC(),
				StatusCode:  rec.status,
				DurationMs:  duration,
				Response: &JournalResponseTelemetry{
					Status:  rec.status,
					Headers: respHeaders,
					Body:    rec.bodyBuf.String(),
				},
			})
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	bodyBuf bytes.Buffer
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.bodyBuf.Len() < maxLoggedBodyBytes {
		remaining := maxLoggedBodyBytes - r.bodyBuf.Len()
		if len(b) > remaining {
			r.bodyBuf.Write(b[:remaining])
		} else {
			r.bodyBuf.Write(b)
		}
	}
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := r.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}
