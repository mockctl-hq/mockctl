package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

type sampleWebhookProvider interface {
	SamplePayload() any
}

type webhookTriggerRequest struct {
	Name      string            `json:"name"`
	TargetURL string            `json:"target_url"`
	Headers   map[string]string `json:"headers"`
	Payload   any               `json:"payload"`
}

type webhookTriggerResponse struct {
	Triggered   bool   `json:"triggered"`
	Webhook     string `json:"webhook"`
	TargetURL   string `json:"target_url"`
	StatusCode  int    `json:"status_code"`
	DeliveredAt string `json:"delivered_at"`
}

func registerWebhookTriggerHandler(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/webhooks/trigger", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}

		var req webhookTriggerRequest
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&req); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_JSON", "invalid JSON payload")
			return
		}

		if req.Name == "" || req.TargetURL == "" {
			writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "name and target_url are required")
			return
		}
		if err := shared.ValidateCallbackURL(req.TargetURL, s.assignedPort); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_TARGET_URL", err.Error())
			return
		}
		if len(s.specWebhooks) > 0 {
			if _, declared := s.specWebhooks[req.Name]; !declared {
				writeAdminError(w, http.StatusNotFound, "UNDECLARED_WEBHOOK", fmt.Sprintf("webhook '%s' is not declared in OpenAPI webhooks", req.Name))
				return
			}
		}

		var payloadBytes []byte
		if req.Payload == nil {
			var sample any
			if sp, ok := s.specWebhooks[req.Name].(sampleWebhookProvider); ok {
				sample = sp.SamplePayload()
			}
			if sample != nil {
				payloadBytes, _ = json.Marshal(sample)
			} else {
				payloadBytes, _ = json.Marshal(map[string]any{
					"event":     req.Name,
					"timestamp": time.Now().UTC().Format(time.RFC3339),
				})
			}
		} else {
			payloadBytes, _ = json.Marshal(req.Payload)
			if v := s.specWebhooks[req.Name]; v != nil {
				if err := v.ValidateJSON(payloadBytes); err != nil {
					writeAdminError(w, http.StatusUnprocessableEntity, "WEBHOOK_SCHEMA_VIOLATION", err.Error())
					return
				}
			}
		}

		httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, req.TargetURL, bytes.NewReader(payloadBytes))
		if err != nil {
			writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("X-Mockctl-Event", shared.StripCRLF(req.Name))
		sec := s.opts.WebhookSecret
		if sec == "" {
			sec = "mockctl_webhook_secret_key"
		}
		oldSec := s.opts.WebhookSecretOld // resolved once at startup (serve.go)
		now := time.Now()
		if hKey, hVal := SignWebhookDual(s.opts.WebhookFormat, sec, oldSec, now, payloadBytes); hKey != "" {
			httpReq.Header.Set(hKey, hVal)
			httpReq.Header.Set("X-Mockctl-Signature", hVal)
		}
		httpReq.Header.Set("X-Signature-Timestamp", strconv.FormatInt(now.Unix(), 10))
		for k, v := range req.Headers {
			cleanK := shared.StripCRLF(k)
			if cleanK != "" {
				httpReq.Header.Set(cleanK, shared.StripCRLF(v))
			}
		}

		client := &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				Proxy:           http.ProxyFromEnvironment,
				TLSClientConfig: BuildClientTLSConfig(s.opts.InsecureTLS, s.opts.CACertPath),
			},
		}
		resp, err := client.Do(httpReq)
		if err != nil {
			writeAdminError(w, http.StatusBadGateway, "WEBHOOK_DELIVERY_FAILED", fmt.Sprintf("Webhook delivery failed: %v", err))
			return
		}
		defer func() { _ = resp.Body.Close() }()

		writeAdminData(w, http.StatusOK, webhookTriggerResponse{
			Triggered:   true,
			Webhook:     req.Name,
			TargetURL:   req.TargetURL,
			StatusCode:  resp.StatusCode,
			DeliveredAt: time.Now().UTC().Format(time.RFC3339),
		})
	})
}
