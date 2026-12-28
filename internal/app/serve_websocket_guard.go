package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// webSocketUpgradeMiddleware rejects WebSocket upgrade handshakes with RFC 6455 426 Upgrade Required (RFC 6.119).
func webSocketUpgradeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connHdr := strings.ToLower(r.Header.Get("Connection"))
		upgHdr := strings.ToLower(r.Header.Get("Upgrade"))
		if strings.Contains(connHdr, "upgrade") && upgHdr == "websocket" {
			w.Header().Set("Upgrade", "")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUpgradeRequired)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   "Upgrade Required",
				"status":  http.StatusUpgradeRequired,
				"message": "WebSocket connections are not supported in headless mock server. WebSockets are scheduled for Phase 3.",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func expect100ContinueMiddlewareWithLimit(maxBodyBytes int64, next http.Handler) http.Handler {
	if maxBodyBytes <= 0 {
		maxBodyBytes = 10 * 1024 * 1024
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expectHdr := strings.ToLower(strings.TrimSpace(r.Header.Get("Expect")))
		if expectHdr == "100-continue" {
			if r.ContentLength > maxBodyBytes {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusExpectationFailed)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Expectation Failed",
					"status":  http.StatusExpectationFailed,
					"message": fmt.Sprintf("Payload Content-Length %d exceeds maximum allowable limit of %d bytes", r.ContentLength, maxBodyBytes),
				})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
