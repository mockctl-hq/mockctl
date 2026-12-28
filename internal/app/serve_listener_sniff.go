package app

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
)

type listenerContextKey string

const rawConnContextKey listenerContextKey = "mockctlRawConn"

// tlsSniffingListener detects accidental TLS ClientHello packets sent to plaintext HTTP ports (RFC 6.123)
// and sniffs RFC 9112 dual Content-Length & Transfer-Encoding request smuggling attempts (RFC 6.135).
type tlsSniffingListener struct {
	net.Listener
	port int
}

func newTLSSniffingListener(ln net.Listener, port int) net.Listener {
	return &tlsSniffingListener{Listener: ln, port: port}
}

func (l *tlsSniffingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &tlsSniffingConn{Conn: c, port: l.port}, nil
}

func (l *tlsSniffingListener) File() (*os.File, error) {
	if f, ok := l.Listener.(interface{ File() (*os.File, error) }); ok {
		return f.File()
	}
	return nil, fmt.Errorf("underlying listener does not support File()")
}

type tlsSniffingConn struct {
	net.Conn
	port                           int
	checked                        bool
	hasConflictingSmugglingHeaders bool
	hasIllegalControlChars         bool
}

func (c *tlsSniffingConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 {
		if !c.checked {
			c.checked = true
			if b[0] == 0x16 {
				_, _ = fmt.Fprintf(os.Stderr, "⚠️  [HTTPS on Plaintext Port] Client connected using HTTPS to plaintext port %d.\n    Please update your request URL to: http://127.0.0.1:%d\n", c.port, c.port)
			}
		}
		if !c.hasConflictingSmugglingHeaders || !c.hasIllegalControlChars {
			rawBytes := b[:n]
			if headerEnd := strings.Index(string(rawBytes), "\r\n\r\n"); headerEnd != -1 {
				headersOnly := string(rawBytes[:headerEnd])
				lowerHeaders := strings.ToLower(headersOnly)
				if strings.Contains(lowerHeaders, "content-length:") && strings.Contains(lowerHeaders, "transfer-encoding:") {
					c.hasConflictingSmugglingHeaders = true
				}
				if strings.Contains(headersOnly, "\x00") {
					c.hasIllegalControlChars = true
				}
			}
		}
	}
	return n, err
}

func smugglingGuardMiddleware(strict bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hasDual := false
		if rawConn, ok := r.Context().Value(rawConnContextKey).(*tlsSniffingConn); ok {
			hasDual = rawConn.hasConflictingSmugglingHeaders
			if rawConn.hasIllegalControlChars {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Bad Request",
					"status":  400,
					"message": "RFC 9112 violation: Header contains illegal control characters",
				})
				return
			}
		}
		for name, vals := range r.Header {
			if strings.ContainsAny(name, "\r\n\x00") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Bad Request",
					"status":  400,
					"message": "RFC 9112 violation: Header contains illegal control characters",
				})
				return
			}
			for _, v := range vals {
				if strings.ContainsAny(v, "\r\n\x00") {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"error":   "Bad Request",
						"status":  400,
						"message": "RFC 9112 violation: Header contains illegal control characters",
					})
					return
				}
			}
		}
		if (r.Header.Get("Content-Length") != "" || r.ContentLength > 0) &&
			(len(r.TransferEncoding) > 0 || r.Header.Get("Transfer-Encoding") != "") {
			hasDual = true
		}

		if hasDual {
			if strict {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Bad Request",
					"status":  400,
					"message": "RFC 9112 violation: Conflicting Content-Length and Transfer-Encoding headers.",
				})
				return
			}
			r.Header.Del("Content-Length")
			r.ContentLength = -1
		}

		next.ServeHTTP(w, r)
	})
}
