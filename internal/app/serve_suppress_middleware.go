package app

import (
	"bufio"
	"bytes"
	"crypto/md5" // #nosec G501 -- MD5 is required by the Content-MD5 protocol header, not for security
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func buildSuppressHeaderKeys(tokens []string) []string {
	out := make([]string, 0, len(tokens)*2)
	for _, t := range tokens {
		token := strings.TrimSpace(t)
		if token != "" {
			out = append(out, http.CanonicalHeaderKey(token), token)
		}
	}
	return out
}

// suppressHeadersMiddleware strips configured response headers before transmission.
func suppressHeadersMiddleware(suppressHeaders string, next http.Handler) http.Handler {
	if suppressHeaders == "" {
		return next
	}

	suppressList := buildSuppressHeaderKeys(strings.Split(suppressHeaders, ","))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &suppressingResponseWriter{
			ResponseWriter: w,
			suppressList:   suppressList,
		}
		next.ServeHTTP(sw, r)
		sw.stripHeaders()
	})
}

type opSuppressRule struct {
	method  string
	path    string
	headers []string
}

// operationSuppressHeadersMiddleware strips per-operation x-suppress-headers declarations.
func operationSuppressHeadersMiddleware(endpoints map[string]generator.EndpointHandler, next http.Handler) http.Handler {
	var rules []opSuppressRule
	for _, ep := range endpoints {
		if len(ep.SuppressHeaders) > 0 {
			rules = append(rules, opSuppressRule{
				method:  ep.Method,
				path:    ep.Path,
				headers: buildSuppressHeaderKeys(ep.SuppressHeaders),
			})
		}
	}
	if len(rules) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, rule := range rules {
			if strings.EqualFold(rule.method, r.Method) && matchEndpointPath(rule.path, r.URL.Path) {
				sw := &suppressingResponseWriter{ResponseWriter: w, suppressList: rule.headers}
				next.ServeHTTP(sw, r)
				sw.stripHeaders()
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type suppressingResponseWriter struct {
	http.ResponseWriter
	suppressList []string
}

func (s *suppressingResponseWriter) stripHeaders() {
	h := s.ResponseWriter.Header()
	for _, key := range s.suppressList {
		h.Del(key)
		h.Del(strings.ToLower(key))
	}
}

func (s *suppressingResponseWriter) WriteHeader(statusCode int) {
	s.stripHeaders()
	s.ResponseWriter.WriteHeader(statusCode)
}

func (s *suppressingResponseWriter) Write(b []byte) (int, error) {
	s.stripHeaders()
	return s.ResponseWriter.Write(b)
}

func (s *suppressingResponseWriter) Flush() { forwardFlush(s.ResponseWriter) }

func (s *suppressingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return forwardHijack(s.ResponseWriter)
}

func (s *suppressingResponseWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// allowedHostsMiddleware validates incoming Host domain against allowlist patterns.
func allowedHostsMiddleware(allowedHosts string, next http.Handler) http.Handler {
	if allowedHosts == "" {
		return next
	}

	patterns := strings.Split(allowedHosts, ",")
	for i, p := range patterns {
		patterns[i] = strings.ToLower(strings.TrimSpace(p))
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if idx := strings.Index(host, ":"); idx != -1 {
			host = host[:idx]
		}
		host = strings.ToLower(strings.TrimSpace(host))

		matched := false
		for _, p := range patterns {
			if p == "" {
				continue
			}
			if p == "*" || p == host {
				matched = true
				break
			}
			if strings.HasPrefix(p, "*.") {
				suffix := strings.TrimPrefix(p, "*")
				if strings.HasSuffix(host, suffix) {
					matched = true
					break
				}
			}
		}

		if !matched {
			msg := fmt.Sprintf("Incoming Host '%s' is not permitted by --allowed-hosts configuration.", r.Host)
			shared.WriteErrorOrProblem(w, r, http.StatusMisdirectedRequest, "MISDIRECTED_REQUEST", "Misdirected Request", msg, map[string]any{
				"error":   "MISDIRECTED_REQUEST",
				"message": msg,
				"host":    r.Host,
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}

// digestValidationMiddleware validates body digest checksums per RFC 3230 / RFC 9530.
// Checksum enforcement applies only in --strict mode.
func digestValidationMiddleware(strict bool, next http.Handler) http.Handler {
	if !strict {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		digestHeader := r.Header.Get("Digest")
		if digestHeader == "" {
			digestHeader = r.Header.Get("Content-Digest")
		}
		contentMD5 := r.Header.Get("Content-MD5")

		if digestHeader == "" && contentMD5 == "" {
			next.ServeHTTP(w, r)
			return
		}

		if r.Body == nil {
			next.ServeHTTP(w, r)
			return
		}

		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		if digestHeader != "" {
			low := strings.ToLower(strings.TrimSpace(digestHeader))
			if strings.HasPrefix(low, "sha-256=") {
				expectedB64 := digestHeader[len("sha-256="):]
				expectedB64 = strings.Trim(expectedB64, "\":")

				h := sha256.Sum256(bodyBytes)
				actualB64 := base64.StdEncoding.EncodeToString(h[:])

				if subtle.ConstantTimeCompare([]byte(expectedB64), []byte(actualB64)) != 1 {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"error":    "PAYLOAD_DIGEST_MISMATCH",
						"message":  "Computed sha-256 digest does not match client-provided Digest header value.",
						"expected": "sha-256=" + expectedB64,
						"received": "sha-256=" + actualB64,
					})
					return
				}
			}
		}

		if contentMD5 != "" {
			h := md5.Sum(bodyBytes) // #nosec G401 -- Content-MD5 protocol verification only
			actualB64 := base64.StdEncoding.EncodeToString(h[:])
			if subtle.ConstantTimeCompare([]byte(contentMD5), []byte(actualB64)) != 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":    "PAYLOAD_DIGEST_MISMATCH",
					"message":  "Computed MD5 digest does not match Content-MD5 header.",
					"expected": contentMD5,
					"received": actualB64,
				})
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}
