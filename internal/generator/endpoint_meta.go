package generator

import "github.com/mockctl-hq/mockctl/internal/spec"

// applyRouteExtensions copies Section 6 vendor extensions and relational metadata onto EndpointHandler.
func applyRouteExtensions(handler *EndpointHandler, route spec.RouteDef) {
	if route.RateLimit > 0 {
		handler.RateLimit = route.RateLimit
	}
	if route.RateLimitBurst > 0 {
		handler.RateLimitBurst = route.RateLimitBurst
	}
	if route.WebhookFormat != "" {
		handler.WebhookFormat = route.WebhookFormat
	}
	if route.TTL > 0 {
		handler.TTL = route.TTL
	}
	if len(route.SuppressHeaders) > 0 {
		handler.SuppressHeaders = append([]string(nil), route.SuppressHeaders...)
	}
	if route.DeletePolicy != "" {
		handler.DeletePolicy = route.DeletePolicy
	}
	if route.UpdatePolicy != "" {
		handler.UpdatePolicy = route.UpdatePolicy
	}
	if len(route.ForeignKeys) > 0 {
		if handler.ForeignKeys == nil {
			handler.ForeignKeys = make(map[string]string, len(route.ForeignKeys))
		}
		for k, v := range route.ForeignKeys {
			handler.ForeignKeys[k] = v
		}
	}
}
