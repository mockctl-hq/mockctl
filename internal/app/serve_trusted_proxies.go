package app

import (
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ParseTrustedCIDRs parses a slice of CIDR blocks or IP addresses into []*net.IPNet.
func ParseTrustedCIDRs(cidrs []string) []*net.IPNet {
	var networks []*net.IPNet
	for _, cidr := range cidrs {
		for _, part := range strings.Split(cidr, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if !strings.Contains(part, "/") {
				if strings.Contains(part, ":") {
					part += "/128"
				} else {
					part += "/32"
				}
			}
			if _, ipNet, err := net.ParseCIDR(part); err == nil && ipNet != nil {
				networks = append(networks, ipNet)
			}
		}
	}
	return networks
}

// IsTrustedProxyAddr reports whether the remote address is a trusted proxy.
// Loopback addresses are implicitly trusted, matching common reverse-proxy practice.
func IsTrustedProxyAddr(remoteAddr string, networks []*net.IPNet) bool {
	if IsIPInCIDRs(remoteAddr, networks) {
		return true
	}
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// IsIPInCIDRs checks if an IP belongs to any of the provided IPNet blocks.
func IsIPInCIDRs(ipStr string, networks []*net.IPNet) bool {
	if len(networks) == 0 {
		return false
	}
	cleanIP := strings.TrimSpace(ipStr)
	if host, _, err := net.SplitHostPort(cleanIP); err == nil {
		cleanIP = host
	}
	cleanIP = strings.Trim(cleanIP, "[]")
	parsed := net.ParseIP(cleanIP)
	if parsed == nil {
		return false
	}
	for _, network := range networks {
		if network.Contains(parsed) {
			return true
		}
	}
	return false
}

func trustedProxyMiddleware(trustedCIDRs []string, logger shared.Logger, next http.Handler) http.Handler {
	networks := ParseTrustedCIDRs(trustedCIDRs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hasForwarded := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Real-IP") != ""
		if hasForwarded {
			if !IsTrustedProxyAddr(r.RemoteAddr, networks) {
				// Untrusted proxy socket attempting to set Forwarded headers (CWE-290)
				r.Header.Del("X-Forwarded-For")
				r.Header.Del("Forwarded")
				r.Header.Del("X-Real-IP")
				if logger != nil {
					logger.Warn(fmt.Sprintf("⚠️ [Security Warning] Untrusted socket '%s' attempted to set X-Forwarded-For; headers stripped (CWE-290 Defense).", r.RemoteAddr))
				}
				w.Header().Set("X-Mockctl-Proxy-Stripped", "true")
			}
		}
		next.ServeHTTP(w, r)
	})
}
