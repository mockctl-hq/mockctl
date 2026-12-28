package app

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/data"
)

// ResolveNegotiatedLocale parses the Accept-Language header per RFC 9110 and returns the primary language tag.
func ResolveNegotiatedLocale(acceptLang, defaultLocale string) string {
	if defaultLocale == "" {
		defaultLocale = "en"
	}
	if strings.TrimSpace(acceptLang) == "" {
		return strings.ToLower(defaultLocale)
	}

	bestLang := ""
	bestQ := -1.0

	for _, item := range strings.Split(acceptLang, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parts := strings.Split(item, ";")
		tag := strings.TrimSpace(parts[0])
		q := 1.0

		for _, param := range parts[1:] {
			param = strings.TrimSpace(param)
			if strings.HasPrefix(param, "q=") {
				if val, err := strconv.ParseFloat(strings.TrimPrefix(param, "q="), 64); err == nil {
					q = val
				}
			}
		}

		if q > bestQ && tag != "*" {
			bestQ = q
			// Extract 2-letter subtag, e.g. "fr-FR" -> "fr"
			subtags := strings.Split(tag, "-")
			bestLang = strings.ToLower(subtags[0])
		}
	}

	if bestLang != "" {
		return bestLang
	}
	return strings.ToLower(defaultLocale)
}

func localeNegotiationMiddleware(defaultLocale string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resolved := ResolveNegotiatedLocale(r.Header.Get("Accept-Language"), defaultLocale)
		ctx := data.ContextWithLocale(r.Context(), resolved)
		w.Header().Set("Content-Language", resolved)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
