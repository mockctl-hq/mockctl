package runtime

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

type securityFailKind int

const (
	failUnauthorized securityFailKind = iota
	failInsufficientScope
)

type securityResult struct {
	kind          securityFailKind
	missingScope  string
	needsBasic    bool
	reasons       []string
	combinedError string
}

// EvaluateSecurityRequirements verifies compound OpenAPI security requirements (backward-compatible wrapper).
func EvaluateSecurityRequirements(r *http.Request, security []map[string][]string) (bool, string, []string) {
	ok, res := EvaluateSecurityRequirementsWithSchemes(r, security, nil, nil)
	if ok {
		return true, "", nil
	}
	return false, res.combinedError, res.reasons
}

// EvaluateSecurityRequirementsWithSchemes verifies compound OpenAPI security requirements using declared scheme metadata.
func EvaluateSecurityRequirementsWithSchemes(r *http.Request, security []map[string][]string, schemeTypes map[string]string, tokens *OAuthTokenStore) (bool, securityResult) {
	if len(security) == 0 {
		return true, securityResult{}
	}

	var allFailures []string
	var finalRes securityResult
	finalRes.kind = failUnauthorized

	for _, reqGroup := range security {
		if len(reqGroup) == 0 {
			return true, securityResult{}
		}

		conjunctionSatisfied := true
		var groupMissing []string

		for schemeName, requiredScopes := range reqGroup {
			sType := ""
			if schemeTypes != nil {
				sType = schemeTypes[schemeName]
			}
			satisfied, reason, isScopeErr, missingScope, isBasic := checkSchemeWithType(r, schemeName, sType, requiredScopes, tokens)
			if !satisfied {
				conjunctionSatisfied = false
				groupMissing = append(groupMissing, fmt.Sprintf("%s (%s)", schemeName, reason))
				if isScopeErr {
					finalRes.kind = failInsufficientScope
					finalRes.missingScope = missingScope
				}
				if isBasic {
					finalRes.needsBasic = true
				}
			}
		}

		if conjunctionSatisfied {
			return true, securityResult{}
		}
		allFailures = append(allFailures, strings.Join(groupMissing, " AND "))
	}

	finalRes.reasons = allFailures
	finalRes.combinedError = fmt.Sprintf("Request failed compound security requirements: %s", strings.Join(allFailures, " OR "))
	return false, finalRes
}

func checkSchemeWithType(r *http.Request, schemeName, schemeType string, requiredScopes []string, tokens *OAuthTokenStore) (bool, string, bool, string, bool) {
	lowerName := strings.ToLower(schemeName)
	lowerType := strings.ToLower(schemeType)

	// Normalize apiKey:<in>:<paramName>
	if strings.HasPrefix(lowerType, "apikey:") {
		parts := strings.SplitN(schemeType, ":", 3)
		if len(parts) == 3 {
			inLoc, paramName := strings.ToLower(parts[1]), parts[2]
			switch inLoc {
			case "header":
				if val := r.Header.Get(paramName); val != "" && !shared.HasCRLF(val) {
					return true, "", false, "", false
				}
				return false, fmt.Sprintf("missing '%s' header", paramName), false, "", false
			case "query":
				if r.URL.Query().Get(paramName) != "" {
					return true, "", false, "", false
				}
				return false, fmt.Sprintf("missing '%s' query parameter", paramName), false, "", false
			case "cookie":
				if c, err := r.Cookie(paramName); err == nil && c != nil && c.Value != "" && !shared.HasCRLF(c.Name) && !shared.HasCRLF(c.Value) {
					return true, "", false, "", false
				}
				return false, fmt.Sprintf("missing '%s' cookie", paramName), false, "", false
			}
		}
	}

	switch {
	case lowerType == "basic" || strings.Contains(lowerName, "basic"):
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(strings.ToLower(auth), "basic ") {
			return false, "missing or malformed Basic auth header", false, "", true
		}
		encoded := strings.TrimSpace(auth[6:])
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || !strings.Contains(string(decoded), ":") {
			return false, "invalid base64 Basic credentials format (expected username:password)", false, "", true
		}
		return true, "", false, "", false

	case lowerType == "oauth2" || lowerType == "openidconnect" || lowerType == "bearer" ||
		strings.Contains(lowerName, "oauth") || strings.Contains(lowerName, "bearer") || strings.Contains(lowerName, "jwt") || strings.Contains(lowerName, "oidc"):
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			return false, "missing or malformed Bearer token", false, "", false
		}
		token := strings.TrimSpace(auth[7:])
		if token == "" || strings.HasPrefix(token, "invalid") || strings.HasPrefix(token, "expired") {
			return false, "token is expired or invalid", false, "", false
		}

		if len(requiredScopes) > 0 {
			scopeSource := ""
			if tokInfo, found := tokens.Lookup(token); found {
				scopeSource = tokInfo.Scope
			} else if jwtScopes := extractJWTScopes(token); jwtScopes != "" {
				scopeSource = jwtScopes
			} else if sHdr := r.Header.Get("X-Mockctl-Scope"); sHdr != "" {
				scopeSource = sHdr
			} else if sHdr := r.Header.Get("X-OAuth-Scopes"); sHdr != "" {
				scopeSource = sHdr
			}
			if scopeSource != "" {
				scopeSet := make(map[string]bool)
				for _, sc := range strings.Fields(scopeSource) {
					scopeSet[sc] = true
				}
				for _, reqScope := range requiredScopes {
					if !scopeSet[reqScope] {
						return false, fmt.Sprintf("missing required scope '%s'", reqScope), true, reqScope, false
					}
				}
			} else if lowerType == "oauth2" || lowerType == "openidconnect" || lowerType == "bearer" {
				return false, fmt.Sprintf("missing required scope '%s'", requiredScopes[0]), true, requiredScopes[0], false
			}
		}
		return true, "", false, "", false

	case strings.Contains(lowerName, "cookie") || strings.Contains(lowerName, "session"):
		for _, cName := range []string{"session_token", schemeName, "session"} {
			if c, err := r.Cookie(cName); err == nil && c != nil && c.Value != "" {
				if shared.HasCRLF(c.Name) || shared.HasCRLF(c.Value) {
					return false, "illegal control characters in authentication cookie", false, "", false
				}
				return true, "", false, "", false
			}
		}
		return false, "Missing required authentication cookie 'session_token'", false, "", false

	case strings.Contains(lowerName, "api") && strings.Contains(lowerName, "key"):
		if r.Header.Get("X-API-Key") != "" || r.Header.Get("x-api-key") != "" || r.URL.Query().Get("api_key") != "" {
			return true, "", false, "", false
		}
		return false, "missing X-API-Key header or api_key parameter", false, "", false

	default:
		headerVal := r.Header.Get(schemeName)
		if headerVal == "" {
			headerVal = r.Header.Get("X-" + schemeName)
		}
		if headerVal == "" {
			kebab := toKebabCase(schemeName)
			headerVal = r.Header.Get("X-" + kebab)
			if headerVal == "" {
				headerVal = r.Header.Get(kebab)
			}
		}
		if headerVal != "" || (schemeType == "" && r.URL.Query().Get(schemeName) != "") {
			return true, "", false, "", false
		}
		return false, fmt.Sprintf("missing credentials for security scheme '%s'", schemeName), false, "", false
	}
}

func toKebabCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r + 32)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FormatSecurityResult writes 401/403 security failures with RFC 7617 / RFC 6750 WWW-Authenticate challenges.
func FormatSecurityResult(w http.ResponseWriter, res securityResult) {
	w.Header().Set("Content-Type", "application/json")
	if res.kind == failInsufficientScope {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer error="insufficient_scope", scope="%s"`, SanitizeHeaderVal(res.missingScope)))
		w.WriteHeader(http.StatusForbidden)
		payload := fmt.Sprintf(`{"error":"INSUFFICIENT_SCOPE","message":%q}`, res.combinedError)
		_, _ = w.Write([]byte(payload))
		return
	}
	if res.needsBasic {
		w.Header().Set("WWW-Authenticate", `Basic realm="Mockctl"`)
	}
	w.WriteHeader(http.StatusUnauthorized)
	payload := fmt.Sprintf(`{"code":"UNAUTHORIZED","error":"SECURITY_REQUIREMENTS_UNSATISFIED","message":%q}`, res.combinedError)
	_, _ = w.Write([]byte(payload))
}

func extractJWTScopes(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return ""
	}
	for _, k := range []string{"scope", "scp"} {
		switch v := claims[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case []any:
			var list []string
			for _, item := range v {
				if s, ok := item.(string); ok && s != "" {
					list = append(list, s)
				}
			}
			if len(list) > 0 {
				return strings.Join(list, " ")
			}
		}
	}
	return ""
}

// FormatSecurityError writes an RFC 9110 401 Unauthorized response.
func FormatSecurityError(w http.ResponseWriter, message string, schemes []string) {
	FormatSecurityResult(w, securityResult{
		kind:          failUnauthorized,
		combinedError: message,
		reasons:       schemes,
	})
}
