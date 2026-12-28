package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/data"
	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

var callbackExprPattern = regexp.MustCompile(`\{\$request\.([^}]+)\}`)

func buildProjectCallbacks(specs []spec.CallbackSpec) []project.CallbackSpec {
	if len(specs) == 0 {
		return nil
	}
	builder := data.NewDefaultPayloadBuilder(data.NewFakeValueProvider())
	out := make([]project.CallbackSpec, 0, len(specs))
	for _, s := range specs {
		payload := s.Example
		if payload == nil && s.PayloadSchema != nil {
			if built, err := builder.BuildFromSchema(context.Background(), s.PayloadSchema); err == nil {
				payload = built
			}
		}
		out = append(out, project.CallbackSpec{
			Name:       s.Name,
			Expression: s.Expression,
			Method:     s.Method,
			Payload:    payload,
		})
	}
	return out
}

func resolveCallbackExpression(expr string, bodyMap map[string]any, r *http.Request) string {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return ""
	}
	unresolved := false
	resolved := callbackExprPattern.ReplaceAllStringFunc(expr, func(match string) string {
		inner := strings.TrimSuffix(strings.TrimPrefix(match, "{$request."), "}")
		var val string
		switch {
		case strings.HasPrefix(inner, "body#/"):
			val = lookupJSONPointer(bodyMap, strings.TrimPrefix(inner, "body#/"))
		case strings.HasPrefix(inner, "query."):
			val = r.URL.Query().Get(strings.TrimPrefix(inner, "query."))
		case strings.HasPrefix(inner, "header."):
			val = r.Header.Get(strings.TrimPrefix(inner, "header."))
		}
		if strings.TrimSpace(val) == "" {
			unresolved = true
		}
		return val
	})
	if unresolved {
		return ""
	}
	return resolved
}

func lookupJSONPointer(root any, pointer string) string {
	if root == nil || pointer == "" {
		return ""
	}
	curr := root
	for _, seg := range strings.Split(pointer, "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		switch node := curr.(type) {
		case map[string]any:
			val, ok := node[seg]
			if !ok || val == nil {
				return ""
			}
			curr = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return ""
			}
			curr = node[idx]
		default:
			return ""
		}
	}
	switch v := curr.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func findMatchingEndpoint(endpoints []project.EndpointHandler, method, reqPath string) *project.EndpointHandler {
	for i := range endpoints {
		if strings.EqualFold(endpoints[i].Method, method) && matchEndpointPath(endpoints[i].Path, reqPath) {
			return &endpoints[i]
		}
	}
	return nil
}

func findMatchingCallbackSpec(ep *project.EndpointHandler, event string) *project.CallbackSpec {
	if ep == nil || len(ep.CallbackSpecs) == 0 {
		return nil
	}
	for i := range ep.CallbackSpecs {
		if strings.EqualFold(ep.CallbackSpecs[i].Name, event) {
			return &ep.CallbackSpecs[i]
		}
	}
	if strings.EqualFold(event, "callback.dispatched") {
		return &ep.CallbackSpecs[0]
	}
	return nil
}

func dispatchDeclaredCallbacks(
	w http.ResponseWriter,
	r *http.Request,
	webhooks *WebhookDispatcher,
	epList []project.EndpointHandler,
	bodyMap map[string]any,
	callbackEvent, dynamicTarget string,
	customDelay time.Duration,
) bool {
	if webhooks == nil {
		return true
	}
	ep := findMatchingEndpoint(epList, r.Method, r.URL.Path)
	opFormat := findEndpointWebhookFormat(epList, r.Method, r.URL.Path)

	if callbackEvent != "" || (dynamicTarget != "" && (ep == nil || len(ep.CallbackSpecs) == 0)) {
		if callbackEvent == "" {
			callbackEvent = "callback.dispatched"
		}
		cbSpec := findMatchingCallbackSpec(ep, callbackEvent)
		target := dynamicTarget
		if target == "" && cbSpec != nil && cbSpec.Expression != "" {
			target = resolveCallbackExpression(cbSpec.Expression, bodyMap, r)
		}
		if target == "" {
			target = webhooks.Target()
		}
		if target == "" {
			target = "http://127.0.0.1:3000/webhook"
		}
		if err := shared.ValidateCallbackURL(target, webhooks.selfPort); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   "INVALID_CALLBACK_URL",
				"message": err.Error(),
			})
			return false
		}
		var payload any = map[string]any{
			"event":     shared.StripCRLF(callbackEvent),
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"path":      r.URL.Path,
		}
		if cbSpec != nil && cbSpec.Payload != nil {
			payload = cbSpec.Payload
		}
		_, _ = fmt.Fprintf(os.Stderr, "⚡ [Webhook Callback: %s -> %s]\n", shared.SanitizeANSI(callbackEvent), shared.SanitizeANSI(target))
		webhooks.DispatchAsynchronouslyWithOptions(context.Background(), target, callbackEvent, payload, "", opFormat, customDelay)
		return true
	}

	if ep == nil || len(ep.CallbackSpecs) == 0 {
		return true
	}
	dispatched := 0
	for _, cb := range ep.CallbackSpecs {
		if !strings.Contains(cb.Expression, "$request.") {
			continue
		}
		target := resolveCallbackExpression(cb.Expression, bodyMap, r)
		if target == "" {
			continue
		}
		if err := shared.ValidateCallbackURL(target, webhooks.selfPort); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   "INVALID_CALLBACK_URL",
				"message": err.Error(),
			})
			return false
		}
		var payload any = map[string]any{
			"event":     shared.StripCRLF(cb.Name),
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"path":      r.URL.Path,
		}
		if cb.Payload != nil {
			payload = cb.Payload
		}
		_, _ = fmt.Fprintf(os.Stderr, "⚡ [Webhook Callback: %s -> %s]\n", shared.SanitizeANSI(cb.Name), shared.SanitizeANSI(target))
		webhooks.DispatchAsynchronouslyWithOptions(context.Background(), target, cb.Name, payload, "", opFormat, customDelay)
		dispatched++
	}

	// An explicitly supplied target (header/query) still wins when no declared
	// callback URL expression resolved.
	if dispatched == 0 && dynamicTarget != "" {
		if err := shared.ValidateCallbackURL(dynamicTarget, webhooks.selfPort); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   "INVALID_CALLBACK_URL",
				"message": err.Error(),
			})
			return false
		}
		payload := map[string]any{
			"event":     "callback.dispatched",
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"path":      r.URL.Path,
		}
		_, _ = fmt.Fprintf(os.Stderr, "⚡ [Webhook Callback: callback.dispatched -> %s]\n", shared.SanitizeANSI(dynamicTarget))
		webhooks.DispatchAsynchronouslyWithOptions(context.Background(), dynamicTarget, "callback.dispatched", payload, "", opFormat, customDelay)
	}
	return true
}
