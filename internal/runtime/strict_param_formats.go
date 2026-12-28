package runtime

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

var (
	hostnamePattern    = regexp.MustCompile(`^([a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9\-]{0,61}[a-zA-Z0-9])(\.([a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9\-]{0,61}[a-zA-Z0-9]))*$`)
	isoDurationPattern = regexp.MustCompile(`^P(?:\d+Y)?(?:\d+M)?(?:\d+W)?(?:\d+D)?(?:T(?:\d+H)?(?:\d+M)?(?:\d+(?:[.,]\d+)?S)?)?$`)
)

// ValidateStringFormat checks common OpenAPI parameter formats in --strict mode.
func ValidateStringFormat(format, val string) bool {
	switch strings.ToLower(format) {
	case "":
		return true
	case "uuid":
		return uuidRegex.MatchString(val)
	case "email":
		addr, err := mail.ParseAddress(val)
		return err == nil && strings.Contains(addr.Address, "@")
	case "date-time":
		if _, err := time.Parse(time.RFC3339, val); err == nil {
			return true
		}
		_, err := time.Parse(time.RFC3339Nano, val)
		return err == nil
	case "date":
		_, err := time.Parse("2006-01-02", val)
		return err == nil
	case "time":
		_, err := time.Parse("15:04:05", val)
		return err == nil
	case "uri", "url", "iri":
		u, err := url.ParseRequestURI(val)
		return err == nil && u.Scheme != ""
	case "uri-reference", "iri-reference":
		if strings.ContainsAny(val, "\r\n\x00 ") {
			return false
		}
		_, err := url.Parse(val)
		return err == nil
	case "duration":
		return len(val) > 1 && val != "PT" && isoDurationPattern.MatchString(val)
	case "ipv4":
		ip := net.ParseIP(val)
		return ip != nil && ip.To4() != nil
	case "ipv6":
		ip := net.ParseIP(val)
		return ip != nil && ip.To4() == nil
	case "hostname":
		return hostnamePattern.MatchString(val)
	case "byte":
		_, err := base64.StdEncoding.DecodeString(val)
		return err == nil
	}
	return true
}

func validateIntBoundsStr(format, val string) bool {
	bitSize := 64
	if strings.EqualFold(format, "int32") {
		bitSize = 32
	}
	_, err := strconv.ParseInt(val, 10, bitSize)
	return err == nil
}

// CheckStrictPathFormats enforces declared schema formats on path parameters in --strict mode.
func CheckStrictPathFormats(w http.ResponseWriter, endpointPath, reqPath string, paramFormats map[string]string) bool {
	if len(paramFormats) == 0 {
		return true
	}
	extracted := extractPathParams(endpointPath, reqPath)
	for name, expectedFormat := range paramFormats {
		val, ok := extracted[name]
		if !ok || val == "" {
			continue
		}
		if !ValidateStringFormat(expectedFormat, val) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"error": map[string]any{
					"code":    "INVALID_PATH_PARAMETER",
					"message": fmt.Sprintf("Path parameter '%s' is invalid: expected format %s, got '%s'", name, expectedFormat, val),
				},
			})
			return false
		}
	}
	return true
}

// CheckStrictQueryParameters validates types, formats, and enums for incoming query params in --strict mode.
func CheckStrictQueryParameters(w http.ResponseWriter, r *http.Request, constraints map[string]*spec.HeaderParamConstraint) bool {
	if len(constraints) == 0 {
		return true
	}
	// Normalize deepObject/bracket notation so leaf constraints are addressable.
	q := FlattenDeepObjectsToQuery(r.URL.Query())
	for name, c := range constraints {
		if c == nil {
			continue
		}
		if strings.EqualFold(c.Type, "object") && c.RejectUnknownChildren {
			prefix := name + "."
			for qKey := range q {
				if strings.HasPrefix(qKey, prefix) {
					rest := strings.TrimPrefix(qKey, prefix)
					child := strings.SplitN(rest, ".", 2)[0]
					if child != "" && !c.AllowedChildren[child] {
						sendQueryParamError(w, qKey, fmt.Sprintf("Query parameter '%s' contains unknown deepObject property '%s'", qKey, child))
						return false
					}
				}
			}
			continue
		}
		val := q.Get(name)
		if val == "" {
			// Flag-style boolean presence (?active) coerces to true instead of erroring.
			if _, present := q[name]; present && strings.EqualFold(c.Type, "boolean") {
				val = "true"
			} else {
				if c.Required && !strings.EqualFold(c.Type, "object") && queryRootPresent(q, name) {
					sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' is required", name))
					return false
				}
				continue
			}
		}
		switch strings.ToLower(c.Type) {
		case "integer":
			if !validateIntBoundsStr(c.Format, val) {
				sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' must be a valid %s integer, received '%s'", name, c.Format, val))
				return false
			}
		case "number":
			if _, err := strconv.ParseFloat(val, 64); err != nil {
				sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' must be of type number, received '%s'", name, val))
				return false
			}
		case "boolean":
			lv := strings.ToLower(strings.TrimSpace(val))
			if lv != "true" && lv != "false" && lv != "1" && lv != "0" && lv != "yes" && lv != "no" && lv != "on" && lv != "off" {
				sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' must be of type boolean, received '%s'", name, val))
				return false
			}
		case "array":
			if !ValidateQueryArrayConstraint(w, q, name, c) {
				return false
			}
			continue
		}
		if c.Format != "" && !ValidateStringFormat(c.Format, val) {
			sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' must match format %s, received '%s'", name, c.Format, val))
			return false
		}
		if len(c.Enum) > 0 {
			matched := false
			for _, ev := range c.Enum {
				if ev == val {
					matched = true
					break
				}
			}
			if !matched {
				sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' must be one of [%s], received '%s'", name, strings.Join(c.Enum, ", "), val))
				return false
			}
		}
	}
	return true
}

// queryRootPresent reports whether the parameter or its parent object was supplied.
func queryRootPresent(q url.Values, name string) bool {
	if _, ok := q[name]; ok {
		return true
	}
	root := name
	if i := strings.Index(name, "."); i >= 0 {
		root = name[:i]
	}
	if _, ok := q[root]; ok {
		return true
	}
	for k := range q {
		if strings.HasPrefix(k, root+".") || strings.HasPrefix(k, root+"[") {
			return true
		}
	}
	return false
}

func sendQueryParamError(w http.ResponseWriter, param, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error": map[string]any{
			"code":      "INVALID_QUERY_PARAMETER",
			"message":   msg,
			"parameter": param,
		},
	})
}

// CheckStrictOptionalMultipartBinaryParts ensures supplied fields marked format:binary in multipart uploads are real file parts.
