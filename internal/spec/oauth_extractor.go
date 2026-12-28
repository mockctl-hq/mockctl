package spec

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// ExtractOAuthFlowMetadata extracts tokenUrl, introspectionUrl, and declared OAuth2 scopes from components.securitySchemes.
func ExtractOAuthFlowMetadata(doc *openapi3.Swagger) []OAuthFlowMeta {
	if doc == nil || len(doc.Components.SecuritySchemes) == 0 {
		return nil
	}
	names := make([]string, 0, len(doc.Components.SecuritySchemes))
	for name := range doc.Components.SecuritySchemes {
		names = append(names, name)
	}
	sort.Strings(names)

	var out []OAuthFlowMeta
	for _, name := range names {
		ref := doc.Components.SecuritySchemes[name]
		if ref == nil || ref.Value == nil || !strings.EqualFold(ref.Value.Type, "oauth2") {
			continue
		}
		ss := ref.Value
		introURL := extractStringExtURL(ss.Extensions, "x-token-introspection-url", "x-introspection-url", "introspectionUrl")
		if ss.Flows == nil {
			if introURL != "" {
				out = append(out, OAuthFlowMeta{IntrospectionURL: introURL})
			}
			continue
		}
		for _, flow := range []*openapi3.OAuthFlow{
			ss.Flows.AuthorizationCode,
			ss.Flows.ClientCredentials,
			ss.Flows.Password,
			ss.Flows.Implicit,
		} {
			if flow == nil {
				continue
			}
			var scopes []string
			for sc := range flow.Scopes {
				scopes = append(scopes, sc)
			}
			sort.Strings(scopes)
			out = append(out, OAuthFlowMeta{
				TokenURL:         normalizeOAuthMirrorPath(flow.TokenURL),
				IntrospectionURL: introURL,
				Scopes:           scopes,
			})
		}
	}
	return out
}

func extractStringExtURL(ext map[string]any, keys ...string) string {
	for _, k := range keys {
		raw, ok := ext[k]
		if !ok || raw == nil {
			continue
		}
		var s string
		switch v := raw.(type) {
		case string:
			s = v
		case json.RawMessage:
			_ = json.Unmarshal(v, &s)
		}
		if s != "" {
			return normalizeOAuthMirrorPath(s)
		}
	}
	return ""
}

func normalizeOAuthMirrorPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "/") {
		return raw
	}
	if u, err := url.Parse(raw); err == nil && u.Path != "" && u.Path != "/" {
		return u.Path
	}
	return ""
}
