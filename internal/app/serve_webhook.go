package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// WebhookRecord captures details of a dispatched asynchronous simulated webhook.
type WebhookRecord struct {
	Timestamp  time.Time `json:"timestamp"`
	TargetURL  string    `json:"target_url"`
	Event      string    `json:"event"`
	Payload    any       `json:"payload"`
	StatusCode int       `json:"status_code"`
	Attempts   int       `json:"attempts"`
	Signature  string    `json:"signature,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// WebhookDispatcher orchestrates simulated background webhook delivery.
type WebhookDispatcher struct {
	mu        sync.RWMutex
	client    *http.Client
	target    string
	delay     time.Duration
	retries   int
	format    string
	secret    string
	secretOld string
	selfPort  int
	stopCh    <-chan struct{}
	journal   *RequestJournal
	waiters   []chan struct{}
	history   []WebhookRecord
	dlq       *WebhookDLQ
}

// SetDLQ wires the per-server dead-letter queue (Batch 4 isolation).
func (wd *WebhookDispatcher) SetDLQ(dlq *WebhookDLQ) { wd.dlq = dlq }

// NewWebhookDispatcher creates a new webhook dispatcher instance.
func NewWebhookDispatcher(target string, delay time.Duration, retries int) *WebhookDispatcher {
	return &WebhookDispatcher{
		client: &http.Client{
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
			},
			Timeout: 5 * time.Second,
		},
		target:  target,
		delay:   delay,
		retries: retries,
		format:  "github",
		history: make([]WebhookRecord, 0, 50),
	}
}

// SetFormat configures the outbound vendor signature profile (stripe, shopify, twilio, github).
func (wd *WebhookDispatcher) SetFormat(format string) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.format = format
}

// SetTLS configures TLS client options for outbound webhooks (insecure verification, custom root CA).
func (wd *WebhookDispatcher) SetTLS(insecure bool, caCertFile string) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	if tr, ok := wd.client.Transport.(*http.Transport); ok {
		tr.TLSClientConfig = BuildClientTLSConfig(insecure, caCertFile)
	}
}

// Target returns the default fallback webhook target URL.
func (wd *WebhookDispatcher) Target() string {
	wd.mu.RLock()
	defer wd.mu.RUnlock()
	return wd.target
}

// History returns a copy of all recorded webhook dispatches.
func (wd *WebhookDispatcher) History() []WebhookRecord {
	wd.mu.RLock()
	defer wd.mu.RUnlock()
	records := make([]WebhookRecord, len(wd.history))
	copy(records, wd.history)
	return records
}

// ClearHistory resets the recorded webhook history buffer.
func (wd *WebhookDispatcher) ClearHistory() {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.history = wd.history[:0]
}

// DispatchAsynchronously launches a background goroutine to deliver the webhook payload.
func (wd *WebhookDispatcher) DispatchAsynchronously(ctx context.Context, targetURL string, event string, payload any) {
	wd.DispatchAsynchronouslyWithDelay(ctx, targetURL, event, payload, 0)
}

// DispatchAsynchronouslyWithDelay schedules background webhook delivery with optional custom latency (RFC 6.150).
func (wd *WebhookDispatcher) DispatchAsynchronouslyWithDelay(ctx context.Context, targetURL string, event string, payload any, customDelay time.Duration) {
	wd.DispatchAsynchronouslyWithSecret(ctx, targetURL, event, payload, "", customDelay)
}

// DispatchAsynchronouslyWithSecret schedules background delivery with specific secret (RFC 6.177, 6.179).
func (wd *WebhookDispatcher) DispatchAsynchronouslyWithSecret(ctx context.Context, targetURL string, event string, payload any, secret string, customDelay time.Duration) {
	wd.DispatchAsynchronouslyWithOptions(ctx, targetURL, event, payload, secret, "", customDelay)
}

// WebhookDeliveryResult captures the outcome of a webhook delivery attempt.
type WebhookDeliveryResult struct {
	Status    int
	Attempts  int
	Err       string
	Signature string
	Aborted   bool
}

// DispatchAsynchronouslyWithOptions schedules background delivery with optional secret and signature format override.
func (wd *WebhookDispatcher) DispatchAsynchronouslyWithOptions(ctx context.Context, targetURL string, event string, payload any, secret, format string, customDelay time.Duration) {
	destination := targetURL
	if destination == "" {
		destination = wd.target
	}
	if destination == "" {
		return // No target configured
	}

	wd.mu.RLock()
	selfPort := wd.selfPort
	stopCh := wd.stopCh
	wd.mu.RUnlock()

	if err := shared.ValidateCallbackURL(destination, selfPort); err != nil {
		wd.record(destination, event, payload, 0, 0, "blocked callback URL: "+err.Error(), "")
		return
	}

	delay := wd.delay
	if customDelay > 0 {
		delay = customDelay
	}
	if delay > 60*time.Second {
		delay = 60 * time.Second
	}

	go func() { // #nosec G118 -- webhook dispatch intentionally outlives the request context
		res := wd.deliver(ctx, stopCh, destination, event, payload, secret, format, delay)
		if res.Aborted {
			return
		}
		if res.Err != "" && wd.dlq != nil {
			wd.dlq.Enqueue(destination, event, payload, res.Status, res.Attempts, res.Err)
		}
		wd.record(destination, event, payload, res.Status, res.Attempts, res.Err, res.Signature)
	}()
}

// deliver performs the retry loop for one webhook delivery. It never touches
// the DLQ: callers decide whether a failure should be enqueued or merged into
// an existing entry (see the DLQ retry flow).
func (wd *WebhookDispatcher) deliver(ctx context.Context, stopCh <-chan struct{}, destination, event string, payload any, secret, format string, delay time.Duration) WebhookDeliveryResult {
	res := WebhookDeliveryResult{}
	if !wd.waitAbortable(ctx, stopCh, delay) {
		res.Aborted = true
		return res
	}

	data, err := json.Marshal(payload)
	if err != nil {
		res.Err = err.Error()
		return res
	}

	attempts := 1 + wd.retries
	var lastErr error
	var statusCode int
	var actualAttempts int
	var sigVal string

	reqCtx := context.Background()
	if stopCh != nil {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithCancel(reqCtx)
		defer cancel()
		go func() {
			select {
			case <-stopCh:
				cancel()
			case <-reqCtx.Done():
			}
		}()
	}

	for attempt := 0; attempt < attempts; attempt++ {
		actualAttempts = attempt + 1
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, destination, bytes.NewReader(data)) // #nosec G704 -- destination is a user-configured mock webhook target
		if reqErr != nil {
			lastErr = reqErr
			break
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Mockctl-Event", shared.StripCRLF(event))
		req.Header.Set("User-Agent", "mockctl-webhook-agent/1.0")

		wd.mu.RLock()
		currentFmt := format
		if currentFmt == "" {
			currentFmt = wd.format
		}
		sec := secret
		if sec == "" {
			sec = wd.secret
		}
		if sec == "" {
			sec = "mockctl_webhook_secret_key"
		}
		oldSec := wd.secretOld
		wd.mu.RUnlock()
		now := time.Now()
		if hKey, hVal := SignWebhookDual(currentFmt, sec, oldSec, now, data); hKey != "" {
			sigVal = hVal
			req.Header.Set(hKey, hVal)
			req.Header.Set("X-Mockctl-Signature", hVal)
		}
		req.Header.Set("X-Signature-Timestamp", strconv.FormatInt(now.Unix(), 10))

		resp, doErr := wd.client.Do(req) // #nosec G704 -- destination is a user-configured mock webhook target
		if doErr == nil {
			statusCode = resp.StatusCode
			_ = resp.Body.Close()
			if statusCode < 500 {
				lastErr = nil
				break
			}
			lastErr = fmt.Errorf("server returned HTTP %d", statusCode)
		} else {
			lastErr = doErr
		}
		if attempt < attempts-1 {
			wd.mu.RLock()
			j := wd.journal
			wd.mu.RUnlock()
			if j != nil {
				j.Record(RequestJournalEntry{
					ID:         uuid.NewString(),
					Method:     http.MethodPost,
					Path:       destination,
					Timestamp:  time.Now().UTC(),
					StatusCode: statusCode,
				})
			}
			backoff := time.Duration(500*(1<<attempt)) * time.Millisecond
			if !wd.waitAbortable(reqCtx, stopCh, backoff) {
				break
			}
		}
	}

	res.Status = statusCode
	res.Attempts = actualAttempts
	res.Signature = sigVal
	if lastErr != nil {
		res.Err = lastErr.Error()
	}
	return res
}

func (wd *WebhookDispatcher) record(target string, event string, payload any, status int, attempts int, errStr string, sig string) {
	wd.mu.Lock()
	rec := WebhookRecord{
		Timestamp:  time.Now(),
		TargetURL:  target,
		Event:      event,
		Payload:    payload,
		StatusCode: status,
		Attempts:   attempts,
		Signature:  sig,
		Error:      errStr,
	}

	if len(wd.history) >= 200 {
		wd.history = wd.history[1:]
	}
	wd.history = append(wd.history, rec)
	j := wd.journal
	wd.mu.Unlock()

	if j != nil {
		j.Record(RequestJournalEntry{
			ID:         uuid.NewString(),
			Method:     http.MethodPost,
			Path:       target,
			Timestamp:  rec.Timestamp.UTC(),
			StatusCode: status,
		})
	}
	wd.notifyWaiters()
}
