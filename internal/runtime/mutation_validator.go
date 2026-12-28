package runtime

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

var fieldRegex = regexp.MustCompile(`Error at "([^\"]+)":`)

// IsStatefulMutation checks if the request is a mutating method targeting stateful storage.
func IsStatefulMutation(method string, hasState bool) bool {
	if !hasState {
		return false
	}
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return true
	default:
		return false
	}
}

// ValidateStatefulMutation validates request body for mutating operations under --validate-mutations.
func ValidateStatefulMutation(w http.ResponseWriter, endpoint generator.EndpointHandler, r *http.Request, bodyBytes []byte) bool {
	if endpoint.RequestValidator == nil || len(bodyBytes) == 0 {
		return true
	}

	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") ||
		strings.Contains(contentType, "json-patch+json") {
		return true
	}

	if err := endpoint.RequestValidator.ValidateJSON(bodyBytes); err != nil {
		errMsg := err.Error()
		field := ""
		if m := fieldRegex.FindStringSubmatch(errMsg); len(m) > 1 {
			field = strings.TrimPrefix(m[1], "/")
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		resp := map[string]any{
			"error":   "STATEFUL_MUTATION_SCHEMA_VIOLATION",
			"message": errMsg,
		}
		if field != "" {
			resp["field"] = field
		}
		_ = json.NewEncoder(w).Encode(resp)
		return false
	}

	return true
}
