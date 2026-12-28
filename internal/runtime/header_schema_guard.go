package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

var uuidRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// CheckStrictHeaderParameters enforces schema type, format, and enum constraints on HTTP headers (RFC 6.147).
func CheckStrictHeaderParameters(w http.ResponseWriter, r *http.Request, constraints map[string]*spec.HeaderParamConstraint) bool {
	for name, c := range constraints {
		if c == nil {
			continue
		}
		val := r.Header.Get(name)
		if val == "" {
			if c.Required {
				sendHeaderError(w, "MISSING_HEADER_PARAMETER", fmt.Sprintf("Missing required header parameter '%s'", name), name)
				return false
			}
			continue
		}

		// 1. Type validation
		switch strings.ToLower(c.Type) {
		case "integer":
			if !validateIntBoundsStr(c.Format, val) {
				sendHeaderError(w, "INVALID_HEADER_PARAMETER", fmt.Sprintf("Header parameter '%s' must be a valid %s integer, received '%s'", name, c.Format, val), name)
				return false
			}
		case "number":
			if _, err := strconv.ParseFloat(val, 64); err != nil {
				sendHeaderError(w, "INVALID_HEADER_PARAMETER", fmt.Sprintf("Header parameter '%s' must be of type number, received '%s'", name, val), name)
				return false
			}
		case "boolean":
			if val != "true" && val != "false" {
				sendHeaderError(w, "INVALID_HEADER_PARAMETER", fmt.Sprintf("Header parameter '%s' must be of type boolean, received '%s'", name, val), name)
				return false
			}
		}

		// 2. Format validation
		if c.Format != "" && !ValidateStringFormat(c.Format, val) {
			sendHeaderError(w, "INVALID_HEADER_PARAMETER", fmt.Sprintf("Header parameter '%s' must match format %s, received '%s'", name, c.Format, val), name)
			return false
		}

		// 3. Enum validation
		if len(c.Enum) > 0 {
			matched := false
			for _, ev := range c.Enum {
				if ev == val {
					matched = true
					break
				}
			}
			if !matched {
				sendHeaderError(w, "INVALID_HEADER_PARAMETER", fmt.Sprintf("Header parameter '%s' must be one of [%s], received '%s'", name, strings.Join(c.Enum, ", "), val), name)
				return false
			}
		}
	}
	return true
}

func sendHeaderError(w http.ResponseWriter, code, msg, param string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error": map[string]any{
			"code":      code,
			"message":   msg,
			"parameter": param,
		},
	})
}
