package app

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// NewProxyFallbackHandler creates a reverse proxy handler that transparently forwards
// unmatched HTTP requests to an upstream target server.
func NewProxyFallbackHandler(upstreamURL string, insecureTLS bool, caCertFile string) (http.Handler, error) {
	if upstreamURL == "" {
		return nil, fmt.Errorf("upstream URL cannot be empty")
	}

	target, err := url.Parse(upstreamURL)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy fallback URL %q: %w", upstreamURL, err)
	}

	proxy := &httputil.ReverseProxy{}
	proxy.Transport = &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: BuildClientTLSConfig(insecureTLS, caCertFile),
	}

	proxy.Rewrite = func(pr *httputil.ProxyRequest) {
		pr.SetURL(target)
		pr.Out.Host = target.Host

		// Set standard X-Forwarded-* proxy headers
		if clientIP, _, err := net.SplitHostPort(pr.In.RemoteAddr); err == nil {
			if prior := pr.In.Header.Get("X-Forwarded-For"); prior != "" {
				clientIP = prior + ", " + clientIP
			}
			pr.Out.Header.Set("X-Forwarded-For", clientIP)
		}

		pr.Out.Header.Set("X-Forwarded-Host", pr.Out.Host)
		if pr.In.TLS != nil {
			pr.Out.Header.Set("X-Forwarded-Proto", "https")
		} else {
			pr.Out.Header.Set("X-Forwarded-Proto", "http")
		}
	}

	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Set("X-Mockctl-Proxied", "true")
		return nil
	}

	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, proxyErr error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":    "BAD_GATEWAY",
			"message": fmt.Sprintf("Failed to reach proxy fallback upstream %s: %v", target.String(), proxyErr),
		})
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Suppress websocket or hop-by-hop upgrade clashes if not supported
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		proxy.ServeHTTP(w, r)
	}), nil
}
