package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// TransientOverride is a temporary static response override for one operation.
type TransientOverride struct {
	ID          string            `json:"id"`
	SessionID   string            `json:"session_id,omitempty"`
	OperationID string            `json:"operation_id,omitempty"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Status      int               `json:"status"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        any               `json:"body,omitempty"`
	Times       int               `json:"times"`
}

// OverrideManager coordinates active transient route overrides and auto-expiration.
type OverrideManager struct {
	mu        sync.RWMutex
	overrides []*TransientOverride
}

// NewOverrideManager initializes a thread-safe override coordinator.
func NewOverrideManager() *OverrideManager {
	return &OverrideManager{
		overrides: make([]*TransientOverride, 0),
	}
}

// Add registers a new transient override stub.
func (m *OverrideManager) Add(o *TransientOverride) *TransientOverride {
	if m == nil {
		return o
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if o.ID == "" {
		o.ID = "ovr-" + uuid.New().String()[:8]
	}
	if o.Status <= 0 {
		o.Status = http.StatusOK
	}
	if o.Times <= 0 {
		o.Times = 1
	}
	o.Method, o.Path = strings.ToUpper(strings.TrimSpace(o.Method)), strings.TrimSpace(o.Path)

	m.overrides = append(m.overrides, o)
	return o
}

// List returns active stubs, optionally filtered by session partition.
func (m *OverrideManager) List(sessionID string) []*TransientOverride {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*TransientOverride
	for _, o := range m.overrides {
		if sessionID != "" && o.SessionID != "" && o.SessionID != sessionID {
			continue
		}
		result = append(result, o)
	}
	if result == nil {
		result = []*TransientOverride{}
	}
	return result
}

// Clear purges all active overrides or a specific one by ID.
func (m *OverrideManager) Clear(sessionID string, id string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if id != "" {
		var kept []*TransientOverride
		for _, o := range m.overrides {
			if o.ID != id {
				kept = append(kept, o)
			}
		}
		m.overrides = kept
		return
	}
	if sessionID != "" {
		var kept []*TransientOverride
		for _, o := range m.overrides {
			if o.SessionID == "" || o.SessionID != sessionID {
				kept = append(kept, o)
			}
		}
		m.overrides = kept
		return
	}

	m.overrides = m.overrides[:0]
}

func matchPathPattern(pattern, actual string) bool {
	if pattern == actual {
		return true
	}
	pSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	aSegs := strings.Split(strings.Trim(actual, "/"), "/")
	if len(pSegs) != len(aSegs) {
		return false
	}
	for i := range pSegs {
		if (strings.HasPrefix(pSegs[i], "{") && strings.HasSuffix(pSegs[i], "}")) || strings.HasPrefix(pSegs[i], ":") {
			continue
		}
		if pSegs[i] != aSegs[i] {
			return false
		}
	}
	return true
}

// MatchAndConsume finds an active override matching method, path, and session.
func (m *OverrideManager) MatchAndConsume(r *http.Request) (*TransientOverride, bool) {
	if m == nil {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	reqMethod := strings.ToUpper(r.Method)
	reqPath := r.URL.Path
	reqSession := shared.SessionFromContext(r.Context())
	if reqSession == "" {
		reqSession = r.Header.Get("X-Mockctl-Session")
	}

	matchIdx := -1
	for i, o := range m.overrides {
		if o.Method != reqMethod {
			continue
		}
		if !matchPathPattern(o.Path, reqPath) {
			continue
		}
		if o.SessionID != "" && o.SessionID != reqSession {
			continue
		}
		matchIdx = i
		break
	}

	if matchIdx < 0 {
		return nil, false
	}

	target := m.overrides[matchIdx]
	target.Times--
	if target.Times <= 0 {
		m.overrides = append(m.overrides[:matchIdx], m.overrides[matchIdx+1:]...)
	}

	return target, true
}

// transientOverridesMiddleware intercepts matching requests and serves the transient stub response.

// UnmarshalJSON accepts the legacy camelCase "sessionId" input alias in
// addition to the canonical snake_case "session_id" output tag (Batch 5,
// PKS-028 §8 — output is snake_case; input stays backward compatible).
func (o *TransientOverride) UnmarshalJSON(data []byte) error {
	type Alias TransientOverride
	aux := struct {
		*Alias
		SessionIDCamel string `json:"sessionId"`
	}{Alias: (*Alias)(o)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if o.SessionID == "" {
		o.SessionID = aux.SessionIDCamel
	}
	return nil
}
