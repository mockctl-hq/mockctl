package runtime

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const maxHistoryPerEntity = 50

// HistoryStore is a per-engine audit-trail store (Batch 4: was the
// process-global historyStore, which leaked revisions across servers).
type HistoryStore struct {
	mu   sync.RWMutex
	revs map[string][]EntityRevision
}

// NewHistoryStore creates an empty isolated history store.
func NewHistoryStore() *HistoryStore {
	return &HistoryStore{revs: make(map[string][]EntityRevision)}
}

// EntityRevision records a snapshot and delta changes of an entity mutation.
type EntityRevision struct {
	Version   int            `json:"version"`
	Method    string         `json:"method"`
	Timestamp string         `json:"timestamp"`
	Changes   map[string]any `json:"changes,omitempty"`
	Snapshot  map[string]any `json:"snapshot"`
}

// EntityHistory represents the full audit trail response.
type EntityHistory struct {
	Collection     string           `json:"collection"`
	ID             string           `json:"id"`
	TotalRevisions int              `json:"total_revisions"`
	Revisions      []EntityRevision `json:"revisions"`
}

func historyKeyForSession(session, collection, id string) string {
	if session != "" {
		return "sess:" + session + ":" + collection + ":" + id
	}
	return collection + ":" + id
}

// Record adds an audit trail entry for an entity mutation.
func (h *HistoryStore) Record(collection, id, method string, changes map[string]any, snapshot map[string]any) {
	h.RecordWithSession("", collection, id, method, changes, snapshot)
}

// RecordWithSession adds a session-scoped audit trail entry for an entity mutation (RFC 6.322).
func (h *HistoryStore) RecordWithSession(session, collection, id, method string, changes map[string]any, snapshot map[string]any) {
	if h == nil || collection == "" || id == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	key := historyKeyForSession(session, collection, id)
	revs := h.revs[key]
	version := len(revs) + 1

	// Clone snapshot
	clonedSnap := make(map[string]any, len(snapshot))
	for k, v := range snapshot {
		clonedSnap[k] = v
	}

	rev := EntityRevision{
		Version:   version,
		Method:    method,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Changes:   changes,
		Snapshot:  clonedSnap,
	}

	if len(revs) >= maxHistoryPerEntity {
		revs = revs[1:]
	}
	h.revs[key] = append(revs, rev)
}

// RecordMutationWithSession computes the delta (when an old doc is given)
// and records a session-scoped audit trail entry.
func (h *HistoryStore) RecordMutationWithSession(session, collection, id, method string, oldDoc, newDoc map[string]any) {
	var delta map[string]any
	if oldDoc != nil {
		delta = CalculateDelta(oldDoc, newDoc)
	}
	h.RecordWithSession(session, collection, id, method, delta, newDoc)
}

// Get returns recorded audit revisions for a resource.
func (h *HistoryStore) Get(collection, id string) *EntityHistory {
	return h.GetWithSession("", collection, id)
}

// GetWithSession returns session-partitioned audit revisions for a resource.
func (h *HistoryStore) GetWithSession(session, collection, id string) *EntityHistory {
	empty := &EntityHistory{
		Collection:     collection,
		ID:             id,
		TotalRevisions: 0,
		Revisions:      []EntityRevision{},
	}
	if h == nil {
		return empty
	}
	h.mu.RLock()
	defer h.mu.RUnlock()

	key := historyKeyForSession(session, collection, id)
	sessPrefix := ""
	if session != "" {
		sessPrefix = "sess:" + session + ":"
	}
	revs, ok := h.revs[key]
	if !ok {
		for k, v := range h.revs {
			if session == "" && strings.HasPrefix(k, "sess:") {
				continue
			}
			if session != "" && !strings.HasPrefix(k, sessPrefix) {
				continue
			}
			trimmed := strings.TrimPrefix(k, sessPrefix)
			if strings.HasSuffix(trimmed, ":"+id) {
				collPart := strings.TrimSuffix(trimmed, ":"+id)
				if collPart == collection || strings.HasSuffix(collPart, "/"+collection) {
					revs = v
					ok = true
					break
				}
			}
		}
	}
	if !ok || len(revs) == 0 {
		return empty
	}

	copiedRevs := make([]EntityRevision, len(revs))
	copy(copiedRevs, revs)

	return &EntityHistory{
		Collection:     collection,
		ID:             id,
		TotalRevisions: len(copiedRevs),
		Revisions:      copiedRevs,
	}
}

// Reset clears all audit trails.
func (h *HistoryStore) Reset() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.revs = make(map[string][]EntityRevision)
}

// CalculateDelta computes changes between old and new state.
func CalculateDelta(oldDoc, newDoc map[string]any) map[string]any {
	delta := make(map[string]any)
	for k, newV := range newDoc {
		if k == "createdAt" || k == "updatedAt" || k == "id" {
			continue
		}
		oldV, exists := oldDoc[k]
		if !exists || fmt.Sprint(oldV) != fmt.Sprint(newV) {
			delta[k] = map[string]any{
				"from": oldV,
				"to":   newV,
			}
		}
	}
	for k, oldV := range oldDoc {
		if k == "createdAt" || k == "updatedAt" || k == "id" {
			continue
		}
		if _, exists := newDoc[k]; !exists {
			delta[k] = map[string]any{
				"from": oldV,
				"to":   nil,
			}
		}
	}
	return delta
}
