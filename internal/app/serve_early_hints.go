package app

import (
	"net/http"
	"strings"
)

// earlyHintsMiddleware emits RFC 8297 103 Early Hints interim headers (RFC 6.267).
func earlyHintsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefer := strings.ToLower(r.Header.Get("Prefer"))
		qEarly := r.URL.Query().Get("__early_hints")

		if strings.Contains(prefer, "early-hints") || qEarly == "true" || r.Header.Get("X-Early-Hints") == "true" {
			link := "</assets/style.css>; rel=preload; as=style, </assets/bundle.js>; rel=preload; as=script"
			if customLink := r.Header.Get("X-Early-Hints-Link"); customLink != "" {
				link = customLink
			}
			w.Header().Set("Link", link)
			w.WriteHeader(103)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}

		next.ServeHTTP(w, r)
	})
}
