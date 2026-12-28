package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/project"
)

// webhookCallbackMiddleware dispatches asynchronous webhooks when requested via Prefer: callback= or ?__callback= or dynamic callback URL (RFC 6.118).
func webhookCallbackMiddleware(webhooks *WebhookDispatcher, endpoints ...[]project.EndpointHandler) func(http.Handler) http.Handler {
	var epList []project.EndpointHandler
	if len(endpoints) > 0 {
		epList = endpoints[0]
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callbackEvent := ""
			dynamicTarget := ""
			var customDelay time.Duration
			if prefer := r.Header.Get("Prefer"); prefer != "" {
				for _, part := range strings.Split(prefer, ",") {
					part = strings.TrimSpace(part)
					lp := strings.ToLower(part)
					if strings.HasPrefix(lp, "callback=") {
						callbackEvent = strings.Trim(strings.TrimPrefix(part, "callback="), "\"")
					} else if strings.HasPrefix(lp, "callback-url=") {
						dynamicTarget = strings.Trim(strings.TrimPrefix(part, "callback-url="), "\"")
					} else if strings.HasPrefix(lp, "callback-delay=") {
						delayStr := strings.Trim(strings.TrimPrefix(part, "callback-delay="), "\"")
						if ms, err := strconv.Atoi(delayStr); err == nil && ms >= 0 {
							customDelay = time.Duration(ms) * time.Millisecond
						}
					}
				}
			}
			if callbackEvent == "" {
				callbackEvent = r.URL.Query().Get("__callback")
			}
			if dynamicTarget == "" {
				dynamicTarget = r.URL.Query().Get("__callback_url")
			}
			if customDelay == 0 {
				if dStr := r.URL.Query().Get("__callback_delay"); dStr != "" {
					if ms, err := strconv.Atoi(dStr); err == nil && ms >= 0 {
						customDelay = time.Duration(ms) * time.Millisecond
					}
				}
			}
			if customDelay > 60*time.Second {
				customDelay = 60 * time.Second
			}
			if dynamicTarget == "" {
				dynamicTarget = r.Header.Get("X-Callback-URL")
			}
			var bodyMap map[string]any
			if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
				bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				if writePayloadTooLargeIfMaxBytes(w, r, err) {
					return
				}
				r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(bodyBytes), r.Body))
				if err == nil {
					if err := json.Unmarshal(bodyBytes, &bodyMap); err == nil && dynamicTarget == "" && endpointDeclaresCallbacks(epList, r.Method, r.URL.Path) {
						if u, ok := bodyMap["callbackUrl"].(string); ok && u != "" {
							dynamicTarget = u
						} else if u, ok := bodyMap["notificationUrl"].(string); ok && u != "" {
							dynamicTarget = u
						} else if u, ok := bodyMap["callback_url"].(string); ok && u != "" {
							dynamicTarget = u
						}
					}
				}
			}

			if callbackEvent != "" && !strings.EqualFold(callbackEvent, "callback.dispatched") && len(epList) > 0 {
				if rejected := validateDeclaredCallback(epList, r.Method, r.URL.Path, callbackEvent); rejected {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"error":   "INVALID_CALLBACK_EVENT",
						"message": "Requested callback event is not declared for this endpoint",
					})
					return
				}
			}

			if !dispatchDeclaredCallbacks(w, r, webhooks, epList, bodyMap, callbackEvent, dynamicTarget, customDelay) {
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// SetSecret configures the default HMAC secret used to sign outbound webhooks.
func (wd *WebhookDispatcher) SetSecret(secret string) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.secret = secret
}

// SetSelfPort records the server's bound port so SSRF checks block self-referential /__mockctl/webhooks loops.
func (wd *WebhookDispatcher) SetSelfPort(port int) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.selfPort = port
}

// SetStopChan binds the server shutdown signal channel for clean abort of pending retries.
func (wd *WebhookDispatcher) SetStopChan(ch <-chan struct{}) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.stopCh = ch
}

// SetJournal binds RequestJournal for outbound webhook attempt telemetry.
func (wd *WebhookDispatcher) SetJournal(j *RequestJournal) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.journal = j
}

// SubscribeWaiter returns a buffered channel notified whenever a new webhook delivery record is committed.
func (wd *WebhookDispatcher) SubscribeWaiter() (chan struct{}, func()) {
	ch := make(chan struct{}, 8)
	wd.mu.Lock()
	wd.waiters = append(wd.waiters, ch)
	wd.mu.Unlock()
	cancel := func() {
		wd.mu.Lock()
		defer wd.mu.Unlock()
		remaining := wd.waiters[:0]
		for _, w := range wd.waiters {
			if w != ch {
				remaining = append(remaining, w)
			}
		}
		wd.waiters = remaining
	}
	return ch, cancel
}

func (wd *WebhookDispatcher) notifyWaiters() {
	wd.mu.RLock()
	waiters := append([]chan struct{}(nil), wd.waiters...)
	wd.mu.RUnlock()
	for _, ch := range waiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (wd *WebhookDispatcher) waitAbortable(ctx context.Context, stopCh <-chan struct{}, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	case <-stopCh:
		return false
	}
}

func validateDeclaredCallback(endpoints []project.EndpointHandler, method, reqPath, event string) bool {
	for _, ep := range endpoints {
		if strings.EqualFold(ep.Method, method) && matchEndpointPath(ep.Path, reqPath) {
			if len(ep.Callbacks) == 0 {
				return false
			}
			for _, declared := range ep.Callbacks {
				if strings.EqualFold(declared, event) {
					return false
				}
			}
			return true
		}
	}
	return false
}

func findEndpointWebhookFormat(endpoints []project.EndpointHandler, method, reqPath string) string {
	for _, ep := range endpoints {
		if ep.WebhookFormat != "" && strings.EqualFold(ep.Method, method) && matchEndpointPath(ep.Path, reqPath) {
			return ep.WebhookFormat
		}
	}
	return ""
}

func configureWebhookDispatcher(wd *WebhookDispatcher, opts ServeOptions, journal *RequestJournal, stopCh <-chan struct{}, port int) {
	if wd == nil {
		return
	}
	if opts.WebhookSecret != "" {
		wd.SetSecret(opts.WebhookSecret)
	}
	if opts.WebhookSecretOld != "" {
		wd.SetSecretOld(opts.WebhookSecretOld)
	}
	if port > 0 {
		wd.SetSelfPort(port)
	}
	wd.SetStopChan(stopCh)
	wd.SetJournal(journal)
}

// endpointDeclaresCallbacks reports whether the matched operation declares any
// OpenAPI callbacks. Body fields named callbackUrl are only treated as webhook
// targets when the contract actually models callbacks.
func endpointDeclaresCallbacks(epList []project.EndpointHandler, method, path string) bool {
	ep := findMatchingEndpoint(epList, method, path)
	return ep != nil && len(ep.CallbackSpecs) > 0
}
