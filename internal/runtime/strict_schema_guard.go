package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// NormalizeQueryAliases maps alias query parameter names to declared canonical names.
func NormalizeQueryAliases(query url.Values, aliases map[string]string) url.Values {
	if query == nil || len(aliases) == 0 {
		return query
	}
	for alias, canonical := range aliases {
		if query.Get(canonical) == "" && query.Get(alias) != "" {
			query.Set(canonical, query.Get(alias))
			query.Del(alias)
		}
	}
	return query
}

// NormalizeCaseInsensitiveQuery maps query parameters case-insensitively to declared OpenAPI query parameters.
func NormalizeCaseInsensitiveQuery(query url.Values, declaredParams []string) url.Values {
	if query == nil || len(declaredParams) == 0 {
		return query
	}
	for _, declared := range declaredParams {
		if query.Has(declared) {
			continue // exact case match takes precedence
		}
		for key := range query {
			if strings.EqualFold(key, declared) {
				query[declared] = query[key]
				delete(query, key)
				break
			}
		}
	}
	return query
}

// CheckDeprecatedProperties inspects incoming payload for deprecated schema properties.
func CheckDeprecatedProperties(payload map[string]any, deprecatedProps []string) (string, bool) {
	if payload == nil || len(deprecatedProps) == 0 {
		return "", false
	}
	var foundList []string
	seen := make(map[string]bool)
	collectDeprecatedProps(payload, deprecatedProps, seen, &foundList)
	if len(foundList) == 0 {
		return "", false
	}
	joined := strings.Join(foundList, ", ")
	_, _ = fmt.Fprintf(os.Stderr, "⚠️  [Deprecated Fields] Request uses deprecated schema properties: %s\n", shared.SanitizeANSI(joined))
	return joined, true
}

func collectDeprecatedProps(payload map[string]any, deprecatedProps []string, seen map[string]bool, out *[]string) {
	for _, dep := range deprecatedProps {
		if _, ok := payload[dep]; ok && !seen[dep] {
			seen[dep] = true
			*out = append(*out, dep)
		}
	}
	for _, v := range payload {
		switch sub := v.(type) {
		case map[string]any:
			collectDeprecatedProps(sub, deprecatedProps, seen, out)
		case []any:
			for _, item := range sub {
				if itemMap, ok := item.(map[string]any); ok {
					collectDeprecatedProps(itemMap, deprecatedProps, seen, out)
				}
			}
		}
	}
}

// CheckNonNullableProperties inspects incoming payload for explicit null literals on non-nullable fields.
func CheckNonNullableProperties(payload map[string]any, nonNullProps map[string]bool) (string, bool) {
	if payload == nil || len(nonNullProps) == 0 {
		return "", false
	}
	for key, val := range payload {
		if val == nil && nonNullProps[key] {
			return key, true
		}
	}
	return "", false
}

// FormatDeprecatedError formats the RFC 9110 422 error for deprecated properties.
func FormatDeprecatedError(w http.ResponseWriter, property string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"error":"DEPRECATED_PROPERTY_REJECTED","message":"Property '%s' is marked deprecated: true and rejected by server policy.","property":"%s"}`, property, property)
	_, _ = w.Write([]byte(payload))
}

// FormatNonNullableError formats the RFC 9110 422 error for null values in non-nullable properties.
func FormatNonNullableError(w http.ResponseWriter, property string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"error":"NON_NULLABLE_PROPERTY_VIOLATION","message":"Property '%s' is non-nullable (type: 'string') and cannot be null.","property":"%s"}`, property, property)
	_, _ = w.Write([]byte(payload))
}

// ValidateRequiredCookies checks for the presence and header-safety of required cookie parameters.
func ValidateRequiredCookies(r *http.Request, requiredCookies []string) (string, bool) {
	for _, cName := range requiredCookies {
		c, err := r.Cookie(cName)
		if err != nil || c == nil || c.Value == "" || shared.HasCRLF(c.Name) || shared.HasCRLF(c.Value) {
			return cName, false
		}
	}
	return "", true
}

// FormatMissingCookieError formats the 400 Bad Request error for missing required cookies.
func FormatMissingCookieError(w http.ResponseWriter, cookieName string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"MISSING_REQUIRED_COOKIE","message":"Missing required cookie parameter: '%s'"}}`, cookieName)
	_, _ = w.Write([]byte(payload))
}

// CheckStrictPathParameters validates that extracted path parameters conform to their declared OpenAPI schema types.
func CheckStrictPathParameters(w http.ResponseWriter, endpointPath, reqPath string, paramTypes, itemsTypes map[string]string) bool {
	extracted := extractPathParams(endpointPath, reqPath)
	for name, expectedType := range paramTypes {
		val, ok := extracted[name]
		if !ok || val == "" {
			continue
		}
		var err error
		switch expectedType {
		case "integer":
			_, err = strconv.Atoi(val)
		case "number":
			_, err = strconv.ParseFloat(val, 64)
		case "boolean":
			if val != "true" && val != "false" {
				err = fmt.Errorf("expected boolean")
			}
		case "array":
			err = validateSimpleArrayParam(val, itemsTypes[name])
		case "object":
			tokens := strings.Split(val, ",")
			if obj := deserializeSimpleObject(tokens); len(obj) == 0 {
				err = fmt.Errorf("expected key-value object tokens or pairs")
			}
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			payload := fmt.Sprintf(`{"success":false,"error":{"code":"INVALID_PATH_PARAMETER","message":"Path parameter '%s' is invalid: expected %s, got '%s'"}}`, name, expectedType, val)
			_, _ = w.Write([]byte(payload)) // #nosec G705 -- JSON validation error payload // #nosec G705 -- JSON validation error payload
			return false
		}
	}
	return true
}

// CheckConstProperties validates that incoming payload properties match their declared const values.
func CheckConstProperties(payload map[string]any, constProps map[string]any) (string, any, bool) {
	for prop, constVal := range constProps {
		if val, exists := payload[prop]; exists {
			valJSON, _ := json.Marshal(val)
			constJSON, _ := json.Marshal(constVal)
			if string(valJSON) != string(constJSON) {
				return prop, constVal, false
			}
		}
	}
	return "", nil, true
}

// FormatConstError formats the 422 Unprocessable Entity error for const violations.
func FormatConstError(w http.ResponseWriter, prop string, constVal any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"SCHEMA_VALIDATION_FAILED","message":"Value of property '%s' must be '%v'"}}`, prop, constVal)
	_, _ = w.Write([]byte(payload))
}

// CheckStrictMultipartFiles validates required file uploads in multipart/form-data requests.
func CheckStrictMultipartFiles(w http.ResponseWriter, r *http.Request, requiredFiles []string) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if len(requiredFiles) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			payload := fmt.Sprintf(`{"success":false,"error":{"code":"MISSING_REQUIRED_FILE","message":"Required file part '%s' is missing in multipart request"}}`, requiredFiles[0])
			_, _ = w.Write([]byte(payload)) // #nosec G705 -- JSON validation error payload
			return false
		}
		return true
	}
	if err := r.ParseMultipartForm(10 * 1024 * 1024); err != nil { // #nosec G120 -- bounded 10MB in-memory parse
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		payload := fmt.Sprintf(`{"success":false,"error":{"code":"INVALID_MULTIPART_FORM","message":%q}}`, err.Error())
		_, _ = w.Write([]byte(payload)) // #nosec G705 -- JSON validation error payload
		return false
	}
	if r.MultipartForm == nil || r.MultipartForm.File == nil {
		if len(requiredFiles) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			payload := fmt.Sprintf(`{"success":false,"error":{"code":"MISSING_REQUIRED_FILE","message":"Required file part '%s' is missing in multipart request"}}`, requiredFiles[0])
			_, _ = w.Write([]byte(payload)) // #nosec G705 -- JSON validation error payload
			return false
		}
		return true
	}
	for _, fName := range requiredFiles {
		files, exists := r.MultipartForm.File[fName]
		if !exists || len(files) == 0 || files[0].Filename == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			payload := fmt.Sprintf(`{"success":false,"error":{"code":"MISSING_REQUIRED_FILE","message":"Required file part '%s' is missing in multipart request"}}`, fName)
			_, _ = w.Write([]byte(payload)) // #nosec G705 -- JSON validation error payload
			return false
		}
	}
	return true
}

// CheckDeprecatedParameters checks if client sent any deprecated query or header parameters and injects Deprecation: @true header + warning badge.
func CheckDeprecatedParameters(w http.ResponseWriter, r *http.Request, depParams, depHeaders []string) {
	for _, p := range depParams {
		if r.URL.Query().Has(p) {
			w.Header().Set("Deprecation", "@true")
			_, _ = fmt.Fprintf(os.Stderr, "⚠️  [DEPRECATED PARAM] Query parameter '%s' on %s is deprecated\n", shared.SanitizeANSI(p), shared.SanitizeANSI(r.URL.Path))
			return
		}
	}
	for _, h := range depHeaders {
		if r.Header.Get(h) != "" {
			w.Header().Set("Deprecation", "@true")
			_, _ = fmt.Fprintf(os.Stderr, "⚠️  [DEPRECATED HEADER] Request header '%s' on %s is deprecated\n", shared.SanitizeANSI(h), shared.SanitizeANSI(r.URL.Path))
			return
		}
	}
}

// CheckStrictContractRules combines security, cookie, path param, header param, and multipart file checks.
func CheckStrictContractRules(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler, tokens *OAuthTokenStore) bool {
	if len(ep.Security) > 0 {
		if satisfied, res := EvaluateSecurityRequirementsWithSchemes(r, ep.Security, ep.SecuritySchemes, tokens); !satisfied {
			FormatSecurityResult(w, res)
			return false
		}
	}
	if len(ep.RequiredCookies) > 0 {
		if missing, ok := ValidateRequiredCookies(r, ep.RequiredCookies); !ok {
			FormatMissingCookieError(w, missing)
			return false
		}
	}
	if len(ep.CookieConstraints) > 0 && !CheckStrictCookieParameters(w, r, ep.CookieConstraints) {
		return false
	}
	if len(ep.PathParamTypes) > 0 && !CheckStrictPathParameters(w, ep.Path, r.URL.Path, ep.PathParamTypes, ep.PathParamItemsTypes) {
		return false
	}
	if len(ep.PathParamFormats) > 0 && !CheckStrictPathFormats(w, ep.Path, r.URL.Path, ep.PathParamFormats) {
		return false
	}
	if len(ep.HeaderConstraints) > 0 && !CheckStrictHeaderParameters(w, r, ep.HeaderConstraints) {
		return false
	}
	if len(ep.QueryParamConstraints) > 0 && !CheckStrictQueryParameters(w, r, ep.QueryParamConstraints) {
		return false
	}
	if len(ep.RequiredFileProps) > 0 && !CheckStrictMultipartFiles(w, r, ep.RequiredFileProps) {
		return false
	}
	if len(ep.OptionalFileProps) > 0 && !CheckStrictOptionalMultipartBinaryParts(w, r, ep) {
		return false
	}
	if len(ep.MultipartPartContentTypes) > 0 && !CheckStrictMultipartPartContentTypes(w, r, ep) {
		return false
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if _, ok := DeserializeAndValidateMultipartPayload(w, r, ep); !ok {
			return false
		}
	}
	return true
}
