package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// accessLogOut is the presentation writer for human-facing serve logs
// (pretty/verbose terminal output). Routing writes through an explicit
// writer (instead of bare fmt.Print* to stdout) keeps formatting in the
// presentation layer (Batch 5, PKS-028 §6.1 / PKS-024 §212).
func accessLogOut() io.Writer { return os.Stdout }

// clockNow returns the injected clock's time, or the real time when unset.
func clockNow(clock shared.Clock) time.Time {
	if clock != nil {
		return clock.Now()
	}
	return time.Now()
}

func writePayloadTooLargeIfMaxBytes(w http.ResponseWriter, r *http.Request, err error) bool {
	var maxErr *http.MaxBytesError
	if err == nil || !errors.As(err, &maxErr) {
		return false
	}
	shared.WriteErrorOrProblem(w, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Payload Too Large", "Request payload exceeds maximum allowed size", map[string]any{
		"success": false,
		"error":   map[string]any{"code": "PAYLOAD_TOO_LARGE", "message": "Request payload exceeds maximum allowed size"},
	})
	return true
}

func emitStructuredAccessLogWithHeaders(clock shared.Clock, logFmt string, verbose bool, endpoints []project.EndpointHandler, r *http.Request, status int, respHdr http.Header, durationMs int64, bodyPreview, respBodyPreview string) {
	const maxVerboseBody = 2048
	if len(bodyPreview) > maxVerboseBody {
		bodyPreview = bodyPreview[:maxVerboseBody] + "...[truncated 2KB]"
	}
	if len(respBodyPreview) > maxVerboseBody {
		respBodyPreview = respBodyPreview[:maxVerboseBody] + "...[truncated 2KB]"
	}
	opID, summary := findEndpointMeta(endpoints, r.Method, r.URL.Path)
	isDep := (respHdr != nil && respHdr.Get("Deprecation") != "") || isEndpointDeprecated(endpoints, r.Method, r.URL.Path)
	var depParams []string
	if respHdr != nil {
		if raw := respHdr.Get("X-Mockctl-Deprecated-Properties"); raw != "" {
			for _, tok := range strings.Split(raw, ",") {
				if t := strings.TrimSpace(tok); t != "" {
					depParams = append(depParams, t)
				}
			}
		}
	}
	traceID := ""
	if respHdr != nil {
		traceID = respHdr.Get("X-Trace-ID")
		if traceID == "" {
			traceID = respHdr.Get("Traceparent")
		}
	}
	if strings.EqualFold(logFmt, "json") {
		level := "INFO"
		if isDep || status >= 500 {
			level = "WARN"
		}
		rec := map[string]any{
			"timestamp":   clockNow(clock).UTC().Format(time.RFC3339),
			"level":       level,
			"method":      shared.SanitizeANSI(r.Method),
			"path":        shared.SanitizeANSI(r.URL.Path),
			"status":      status,
			"duration_ms": durationMs,
			"client_ip":   shared.SanitizeANSI(r.RemoteAddr),
			"headers":     maskHeaderValues(r.Header, true),
		}
		if traceID != "" {
			rec["trace_id"] = shared.SanitizeANSI(traceID)
		}
		if isDep {
			rec["deprecated"] = true
		}
		if len(depParams) > 0 {
			rec["deprecated_params"] = depParams
		}
		if opID != "" {
			cleanOp := shared.SanitizeANSI(opID)
			rec["operation_id"] = cleanOp
		}
		if summary != "" {
			rec["summary"] = shared.SanitizeANSI(summary)
		}
		if r.URL.RawQuery != "" {
			rec["query"] = shared.SanitizeANSI(shared.MaskSensitiveQuery(r.URL.RawQuery))
		}
		if verbose && bodyPreview != "" {
			rec["body_preview"] = shared.SanitizeANSI(bodyPreview)
		}
		if verbose && respBodyPreview != "" {
			rec["response_body_preview"] = shared.SanitizeANSI(respBodyPreview)
		}
		if b, err := json.Marshal(rec); err == nil {
			_, _ = io.WriteString(accessLogOut(), string(b)+"\n")
		}
		return
	}
	if verbose {
		meta := ""
		if opID != "" || summary != "" {
			meta = fmt.Sprintf(" [op=%s summary=%q]", shared.SanitizeANSI(opID), shared.SanitizeANSI(summary))
		}
		depBadge := ""
		if isDep {
			depBadge = " " + ansiYellow("⚠️ [Deprecated]")
		}
		_, _ = fmt.Fprintf(accessLogOut(), "\r\n🔍 [VERBOSE ACCESS] %s %s -> %d (%dms)%s%s\r\n", shared.SanitizeANSI(r.Method), shared.SanitizeANSI(r.URL.Path), status, durationMs, meta, depBadge)
		if len(r.Header) > 0 {
			_, _ = io.WriteString(accessLogOut(), "   Headers:\r\n")
			for k, v := range maskHeaderValues(r.Header, true) {
				_, _ = fmt.Fprintf(accessLogOut(), "     %s: %s\r\n", shared.SanitizeANSI(k), strings.Join(v, ", "))
			}
		}
		if len(r.URL.Query()) > 0 {
			_, _ = fmt.Fprintf(accessLogOut(), "   Query: %s\r\n", shared.SanitizeANSI(shared.MaskSensitiveQuery(r.URL.RawQuery)))
		}
		if bodyPreview != "" {
			_, _ = fmt.Fprintf(accessLogOut(), "   Body (<=2KB): %s\r\n", shared.SanitizeANSI(bodyPreview))
		}
		if respBodyPreview != "" {
			_, _ = fmt.Fprintf(accessLogOut(), "   Response Body (<=2KB): %s\r\n", shared.SanitizeANSI(respBodyPreview))
		}
	}
}

func isEndpointDeprecated(endpoints []project.EndpointHandler, method, reqPath string) bool {
	for _, ep := range endpoints {
		if ep.DeprecatedOperation && strings.EqualFold(ep.Method, method) && matchEndpointPath(ep.Path, reqPath) {
			return true
		}
	}
	return false
}

func resolveCollectionPK(endpoints []project.EndpointHandler, col string) string {
	for _, ep := range endpoints {
		if ep.PrimaryKeyField == "" {
			continue
		}
		seg := strings.Trim(ep.Path, "/")
		for _, p := range strings.Split(seg, "/") {
			if strings.EqualFold(p, col) {
				return ep.PrimaryKeyField
			}
		}
	}
	return "id"
}

func computeRouteDelta(before, after []project.EndpointHandler) (added, modified, removed int) {
	bMap := make(map[string]string, len(before))
	for _, ep := range before {
		bMap[ep.Method+" "+ep.Path] = routeSignature(ep)
	}
	aSet := make(map[string]bool, len(after))
	for _, ep := range after {
		k := ep.Method + " " + ep.Path
		aSet[k] = true
		if sig, ok := bMap[k]; !ok {
			added++
		} else if sig != routeSignature(ep) {
			modified++
		}
	}
	for k := range bMap {
		if !aSet[k] {
			removed++
		}
	}
	return added, modified, removed
}

// routeSignature captures the fields whose change means an existing route changed.
func routeSignature(ep project.EndpointHandler) string {
	return ep.OperationID + "|" + ep.Summary + "|" + ep.PrimaryKeyField + "|" + ep.WebhookFormat + "|" +
		fmt.Sprint(ep.Callbacks) + "|" + fmt.Sprint(ep.DeprecatedOperation) + "|" + fmt.Sprint(ep.Tags)
}
