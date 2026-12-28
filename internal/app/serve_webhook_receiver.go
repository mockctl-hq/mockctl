package app

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// InboundWebhookEntry records an incoming webhook delivery.
type InboundWebhookEntry struct {
	DeliveryID        string            `json:"delivery_id"`
	Name              string            `json:"name"`
	Timestamp         time.Time         `json:"timestamp"`
	Headers           map[string]string `json:"headers"`
	Payload           any               `json:"payload"`
	RawBody           string            `json:"raw_body"`
	SignatureVerified bool              `json:"signature_verified"`
}

// InboundWebhookJournal maintains a thread-safe log of received webhooks.
type InboundWebhookJournal struct {
	mu      sync.RWMutex
	entries []InboundWebhookEntry
}

// NewInboundWebhookJournal initializes a fresh webhook journal.
func NewInboundWebhookJournal() *InboundWebhookJournal {
	return &InboundWebhookJournal{
		entries: make([]InboundWebhookEntry, 0),
	}
}

// Record stores a new received webhook entry.
func (j *InboundWebhookJournal) Record(entry InboundWebhookEntry) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, entry)
}

// Entries returns recorded webhooks, optionally filtered by webhook name and count limit.
func (j *InboundWebhookJournal) Entries(name string, limit int) []InboundWebhookEntry {
	j.mu.RLock()
	defer j.mu.RUnlock()
	var result []InboundWebhookEntry
	for _, e := range j.entries {
		if name != "" && !strings.EqualFold(e.Name, name) {
			continue
		}
		result = append(result, e)
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	if result == nil {
		result = make([]InboundWebhookEntry, 0)
	}
	return result
}

// Clear flushes all recorded inbound webhooks.
func (j *InboundWebhookJournal) Clear() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = make([]InboundWebhookEntry, 0)
}

// registerWebhookReceiverHandler mounts inbound webhook routes:
// POST /__mockctl/webhooks/receive/{name}
// GET /__mockctl/webhooks/journal
// DELETE /__mockctl/webhooks/journal
func registerWebhookReceiverHandler(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/webhooks/receive/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/__mockctl/webhooks/receive/")
		name = strings.TrimSpace(name)
		if name == "" {
			writeAdminError(w, http.StatusBadRequest, "MISSING_WEBHOOK_NAME", "Webhook name path parameter is required")
			return
		}

		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "Failed to read body")
			return
		}

		secret := s.opts.WebhookSecret
		oldSecret := s.opts.WebhookSecretOld // resolved once at startup (serve.go)
		sigHeader := r.Header.Get("X-Hub-Signature-256")
		sigVerified := false
		if secret != "" {
			valid := verifyHMACSHA256(bodyBytes, secret, sigHeader) || (oldSecret != "" && verifyHMACSHA256(bodyBytes, oldSecret, sigHeader))
			if !valid {
				writeAdminError(w, http.StatusUnauthorized, "INVALID_WEBHOOK_SIGNATURE", "HMAC signature verification failed")
				return
			}
			sigVerified = true
		} else if sigHeader != "" {
			valid := verifyHMACSHA256(bodyBytes, "mockctl_webhook_secret_key", sigHeader) || (oldSecret != "" && verifyHMACSHA256(bodyBytes, oldSecret, sigHeader))
			if !valid {
				writeAdminError(w, http.StatusUnauthorized, "INVALID_WEBHOOK_SIGNATURE", "HMAC signature verification failed")
				return
			}
			sigVerified = true
		}

		var payloadObj any
		if len(bodyBytes) > 0 {
			dec := json.NewDecoder(bytes.NewReader(bodyBytes))
			dec.UseNumber()
			_ = dec.Decode(&payloadObj)
		}
		if v := s.specWebhooks[name]; v != nil {
			if err := v.ValidateJSON(bodyBytes); err != nil {
				writeAdminError(w, http.StatusUnprocessableEntity, "WEBHOOK_SCHEMA_VIOLATION", err.Error())
				return
			}
		}

		headers := make(map[string]string)
		for k, vals := range maskHeaderValues(r.Header, false) {
			if len(vals) > 0 {
				headers[k] = vals[0]
			}
		}

		deliveryID := fmt.Sprintf("wh_del_%d", time.Now().UnixNano())
		entry := InboundWebhookEntry{
			DeliveryID:        deliveryID,
			Name:              name,
			Timestamp:         s.now().UTC(),
			Headers:           headers,
			Payload:           payloadObj,
			RawBody:           string(bodyBytes),
			SignatureVerified: sigVerified,
		}

		if s.inboundWebhooks != nil {
			s.inboundWebhooks.Record(entry)
		}

		writeAdminData(w, http.StatusOK, map[string]any{
			"status":      "received",
			"name":        name,
			"delivery_id": deliveryID,
		})
	})

	mux.HandleFunc("/__mockctl/webhooks/journal", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet && r.Method != http.MethodDelete {
			writeAdminMethodNotAllowed(w)
			return
		}
		if s.inboundWebhooks == nil {
			writeAdminData(w, http.StatusOK, []InboundWebhookEntry{})
			return
		}

		if r.Method == http.MethodDelete {
			s.inboundWebhooks.Clear()
			writeAdminData(w, http.StatusOK, map[string]any{"status": "cleared"})
			return
		}

		nameFilter := r.URL.Query().Get("name")
		limit := 0
		if lStr := r.URL.Query().Get("limit"); lStr != "" {
			if parsed, err := strconv.Atoi(lStr); err == nil && parsed > 0 {
				limit = parsed
			}
		}

		entries := s.inboundWebhooks.Entries(nameFilter, limit)
		writeAdminData(w, http.StatusOK, entries)
	})
}

func verifyHMACSHA256(data []byte, secret, signatureHeader string) bool {
	rawSig := strings.TrimPrefix(signatureHeader, "sha256=")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(data)
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(rawSig), []byte(expectedSig))
}
