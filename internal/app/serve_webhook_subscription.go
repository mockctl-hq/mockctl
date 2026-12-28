package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// WebhookSubscription represents an active dynamic webhook listener.
type WebhookSubscription struct {
	ID        string    `json:"id"`
	Webhook   string    `json:"webhook"`
	TargetURL string    `json:"target_url"`
	Secret    string    `json:"secret,omitempty"`
	Created   time.Time `json:"created"`
}

// WebhookSubscriptionManager coordinates dynamic runtime webhook subscriptions.
type WebhookSubscriptionManager struct {
	mu            sync.RWMutex
	subscriptions []*WebhookSubscription
}

// NewWebhookSubscriptionManager creates a thread-safe subscription manager.
func NewWebhookSubscriptionManager() *WebhookSubscriptionManager {
	return &WebhookSubscriptionManager{
		subscriptions: make([]*WebhookSubscription, 0),
	}
}

// Subscribe adds a new dynamic webhook subscriber.
func (m *WebhookSubscriptionManager) Subscribe(webhook, targetURL, secret string) *WebhookSubscription {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	sub := &WebhookSubscription{
		ID:        "sub-" + uuid.NewString()[:8],
		Webhook:   webhook,
		TargetURL: targetURL,
		Secret:    secret,
		Created:   time.Now().UTC(),
	}
	m.subscriptions = append(m.subscriptions, sub)
	return sub
}

// List returns all active subscriptions.
func (m *WebhookSubscriptionManager) List() []*WebhookSubscription {
	if m == nil {
		return []*WebhookSubscription{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	res := make([]*WebhookSubscription, len(m.subscriptions))
	copy(res, m.subscriptions)
	return res
}

// Clear purges all active subscriptions or a specific one by ID.
func (m *WebhookSubscriptionManager) Clear(id string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if id != "" {
		var kept []*WebhookSubscription
		for _, s := range m.subscriptions {
			if s.ID != id {
				kept = append(kept, s)
			}
		}
		m.subscriptions = kept
		return
	}
	m.subscriptions = m.subscriptions[:0]
}

// FindSubscribers finds subscribers matching an event name or collection.
func (m *WebhookSubscriptionManager) FindSubscribers(eventOrCollection string) []*WebhookSubscription {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	var matched []*WebhookSubscription
	norm := strings.ToLower(strings.TrimSpace(eventOrCollection))
	stem := strings.TrimSuffix(norm, "s")
	for _, s := range m.subscriptions {
		sn := strings.ToLower(strings.TrimSpace(s.Webhook))
		sStem := strings.TrimSuffix(strings.TrimSuffix(sn, "created"), "s")
		if sn == norm || sn == norm+"created" || sn == stem+"created" || sStem == stem || strings.Contains(sn, stem) || strings.Contains(norm, sStem) {
			matched = append(matched, s)
		}
	}
	return matched
}

// registerWebhookSubscriptionHandler mounts dynamic subscription management endpoints.
func registerWebhookSubscriptionHandler(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/webhooks/subscribe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		if s.webhookSubs == nil {
			s.webhookSubs = NewWebhookSubscriptionManager()
		}

		var req struct {
			Webhook   string `json:"webhook"`
			TargetURL string `json:"target_url"`
			Secret    string `json:"secret"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Webhook == "" || req.TargetURL == "" {
			writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "webhook and target_url are required")
			return
		}
		if err := shared.ValidateCallbackURL(req.TargetURL, s.assignedPort); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_TARGET_URL", err.Error())
			return
		}

		sub := s.webhookSubs.Subscribe(req.Webhook, req.TargetURL, req.Secret)
		writeAdminData(w, http.StatusCreated, map[string]any{
			"subscribed":   true,
			"subscription": sub,
		})
	})

	mux.HandleFunc("/__mockctl/webhooks/subscriptions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if s.webhookSubs == nil {
			s.webhookSubs = NewWebhookSubscriptionManager()
		}

		switch r.Method {
		case http.MethodGet:
			writeAdminData(w, http.StatusOK, s.webhookSubs.List()) // #nosec G117 -- subscription secret is part of the mock admin API response
		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			s.webhookSubs.Clear(id)
			writeAdminData(w, http.StatusOK, map[string]any{"cleared": true})
		default:
			writeAdminMethodNotAllowed(w)
		}
	})
}

// DispatchMatchingSubscribers delivers events to all registered webhook subscribers matching the collection or event.
func (s *HeadlessServer) DispatchMatchingSubscribers(eventOrCollection string, payload any) {
	if s == nil || s.webhookSubs == nil || s.webhooks == nil {
		return
	}
	subs := s.webhookSubs.FindSubscribers(eventOrCollection)
	for _, sub := range subs {
		s.webhooks.DispatchAsynchronouslyWithSecret(context.Background(), sub.TargetURL, sub.Webhook, payload, sub.Secret, 0)
	}
}

// statefulWebhookTriggerMiddleware checks if a POST/PUT/DELETE request modified a collection and triggers subscribers.
func statefulWebhookTriggerMiddleware(s *HeadlessServer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/__mockctl/") || (r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch) {
				next.ServeHTTP(w, r)
				return
			}

			var bodyBytes []byte
			if r.Body != nil {
				maxRead := int64(10 << 20)
				if s != nil && s.opts.MaxBodyBytes > 0 {
					maxRead = s.opts.MaxBodyBytes + 1
				}
				buf, readErr := io.ReadAll(io.LimitReader(r.Body, maxRead))
				if writePayloadTooLargeIfMaxBytes(w, r, readErr) {
					return
				}
				bodyBytes = buf
				r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), r.Body))
			}

			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			if rec.status == http.StatusOK || rec.status == http.StatusCreated || rec.status == http.StatusAccepted {
				cleanPath := strings.Trim(r.URL.Path, "/")
				parts := strings.Split(cleanPath, "/")
				collection := parts[len(parts)-1]
				var payload any
				if len(bodyBytes) > 0 {
					dec := json.NewDecoder(bytes.NewReader(bodyBytes))
					dec.UseNumber()
					_ = dec.Decode(&payload)
				}
				if payload == nil && rec.bodyBuf.Len() > 0 {
					dec := json.NewDecoder(bytes.NewReader(rec.bodyBuf.Bytes()))
					dec.UseNumber()
					_ = dec.Decode(&payload)
				}
				s.DispatchMatchingSubscribers(collection, payload)
			}
		})
	}
}
