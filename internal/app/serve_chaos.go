package app

import (
	"net"
	"net/http"
	"strings"
)

// chaosFaultMiddleware simulates raw TCP connection severance and mid-stream partial truncations (RFC 6.38, 6.115).
func chaosFaultMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefer := r.Header.Get("Prefer")
		errQuery := r.URL.Query().Get("__error")

		if errQuery == "disconnect" || strings.Contains(prefer, "error=disconnect") {
			if disconnectClientSocket(w, r) {
				return
			}
		}

		if errQuery == "truncate" || strings.Contains(prefer, "error=truncate") {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", "1024")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"items": [{"id": 1, "name": "truncated_payload_start"`))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			_ = disconnectClientSocket(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func disconnectClientSocket(w http.ResponseWriter, r *http.Request) bool {
	rawVal := r.Context().Value(rawConnContextKey)
	if rawConn, ok := rawVal.(*tlsSniffingConn); ok && rawConn != nil {
		_ = rawConn.Close()
		return true
	}
	if conn, ok := rawVal.(net.Conn); ok && conn != nil {
		_ = conn.Close()
		return true
	}
	if hj, ok := w.(http.Hijacker); ok {
		conn, _, _ := hj.Hijack()
		if conn != nil {
			_ = conn.Close()
			return true
		}
	}
	return false
}
