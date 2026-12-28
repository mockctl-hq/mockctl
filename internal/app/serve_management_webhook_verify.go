package app

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// registerWebhookVerifyRoute mounts GET /__mockctl/webhooks/verify (RFC 6.291).
func registerWebhookVerifyRoute(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/webhooks/verify", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		if s.webhooks == nil {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"verified":false,"count":0,"deliveries":[]}`))
			return
		}

		eventFilter := r.URL.Query().Get("event")
		targetFilter := r.URL.Query().Get("target")
		times := 1
		if tStr := r.URL.Query().Get("times"); tStr != "" {
			if tVal, err := strconv.Atoi(tStr); err == nil && tVal > 0 {
				times = tVal
			}
		}
		var timeout time.Duration
		if toStr := r.URL.Query().Get("timeout"); toStr != "" {
			if d, err := time.ParseDuration(toStr); err == nil {
				timeout = d
			}
		}

		notifyCh, unsubscribe := s.webhooks.SubscribeWaiter()
		defer unsubscribe()

		deadline := time.Now().Add(timeout)
		var timerCh <-chan time.Time
		if timeout > 0 {
			timer := time.NewTimer(timeout)
			defer timer.Stop()
			timerCh = timer.C
		}

		for {
			history := s.webhooks.History()
			var matched []WebhookRecord
			for _, rec := range history {
				if eventFilter != "" && rec.Event != eventFilter {
					continue
				}
				if targetFilter != "" && rec.TargetURL != targetFilter {
					continue
				}
				matched = append(matched, rec)
			}

			if len(matched) >= times {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"verified":        true,
					"event":           eventFilter,
					"delivered_count": len(matched),
					"count":           len(matched),
					"deliveries":      matched,
				})
				return
			}

			if timeout <= 0 || time.Now().After(deadline) {
				status := http.StatusOK
				if timeout > 0 {
					status = http.StatusPreconditionFailed
				} else if r.URL.Query().Get("strict") == "true" {
					status = http.StatusNotFound
				}
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"verified":        false,
					"error":           "WEBHOOK_DELIVERY_TIMEOUT",
					"event":           eventFilter,
					"delivered_count": len(matched),
					"expected_count":  times,
					"count":           len(matched),
					"deliveries":      matched,
				})
				return
			}

			select {
			case <-r.Context().Done():
				return
			case <-notifyCh:
			case <-timerCh:
			}
		}
	})
}
