package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

func parseCustomTrailers(r *http.Request) ([]string, map[string]string) {
	if r == nil {
		return nil, nil
	}
	pref := r.Header.Get("Prefer")
	if !strings.Contains(strings.ToLower(pref), "trailer") {
		return nil, nil
	}
	var keys []string
	vals := make(map[string]string)
	for _, seg := range strings.Split(pref, ";") {
		for _, part := range strings.Split(seg, ",") {
			part = strings.TrimSpace(part)
			lp := strings.ToLower(part)
			if strings.HasPrefix(lp, "trailer=") {
				rawKV := strings.Trim(part[8:], "\"")
				if colonIdx := strings.Index(rawKV, ":"); colonIdx > 0 {
					k := shared.StripCRLF(strings.TrimSpace(rawKV[:colonIdx]))
					v := shared.StripCRLF(strings.TrimSpace(rawKV[colonIdx+1:]))
					if k != "" {
						keys = append(keys, k)
						vals[k] = v
					}
				}
			}
		}
	}
	return keys, vals
}

// PrepareTrailers checks if the client requested trailer headers (TE: trailers or Prefer: trailer=...).
// If so, configures the initial Trailer declaration and removes Content-Length for chunked transfer.
func PrepareTrailers(w http.ResponseWriter, r *http.Request) bool {
	te := strings.ToLower(r.Header.Get("TE"))
	pref := strings.ToLower(r.Header.Get("Prefer"))
	if strings.Contains(te, "trailers") || strings.Contains(pref, "trailer") {
		names := []string{"X-Checksum-SHA256", "Server-Timing"}
		customKeys, _ := parseCustomTrailers(r)
		names = append(names, customKeys...)
		w.Header().Set("Trailer", strings.Join(names, ", "))
		w.Header().Del("Content-Length")
		return true
	}
	return false
}

// FlushTrailers computes body digest and sets trailer headers on the chunked stream.
func FlushTrailers(w http.ResponseWriter, serializedBytes []byte, startTime time.Time) {
	FlushTrailersWithRequest(w, nil, serializedBytes, startTime)
}

// FlushTrailersWithRequest computes body digest and sets built-in plus Prefer custom trailer headers.
func FlushTrailersWithRequest(w http.ResponseWriter, r *http.Request, serializedBytes []byte, startTime time.Time) {
	hash := sha256.Sum256(serializedBytes)
	checksum := hex.EncodeToString(hash[:])
	durationMs := float64(time.Since(startTime).Microseconds()) / 1000.0
	if durationMs < 0.1 {
		durationMs = 0.5
	}

	w.Header().Set(http.TrailerPrefix+"X-Checksum-SHA256", checksum)
	w.Header().Set(http.TrailerPrefix+"Server-Timing", fmt.Sprintf("total;dur=%.2f", durationMs))
	_, customVals := parseCustomTrailers(r)
	for k, v := range customVals {
		w.Header().Set(http.TrailerPrefix+k, v)
	}
}
