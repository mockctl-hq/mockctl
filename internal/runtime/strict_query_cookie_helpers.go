package runtime

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// CheckStrictCookieParameters validates incoming cookie values against schema type/format/enum constraints (RFC 6.25).
func CheckStrictCookieParameters(w http.ResponseWriter, r *http.Request, constraints map[string]*spec.HeaderParamConstraint) bool {
	if len(constraints) == 0 {
		return true
	}
	for name, c := range constraints {
		if c == nil {
			continue
		}
		ck, err := r.Cookie(name)
		if err != nil || ck == nil || ck.Value == "" {
			continue
		}
		val := ck.Value
		if shared.HasCRLF(ck.Name) || shared.HasCRLF(val) {
			sendCookieParamError(w, name, fmt.Sprintf("Cookie '%s' contains unsafe characters", name))
			return false
		}
		if !validateScalarValue(c.Type, c.Format, c.Enum, val) {
			sendCookieParamError(w, name, fmt.Sprintf("Cookie '%s' violated schema constraint (expected %s/%s)", name, c.Type, c.Format))
			return false
		}
	}
	return true
}

func sendCookieParamError(w http.ResponseWriter, cookieName, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = w.Write([]byte(fmt.Sprintf(`{"success":false,"error":{"code":"INVALID_COOKIE_PARAMETER","message":%q,"parameter":%q}}`, msg, cookieName)))
}

// ValidateQueryArrayConstraint checks query array serialization explode rules and element item constraints (RFC 6.165, 6.220).
func ValidateQueryArrayConstraint(w http.ResponseWriter, q url.Values, name string, c *spec.HeaderParamConstraint) bool {
	rawVals := q[name]
	if len(rawVals) == 0 {
		return true
	}
	if c.Explode != nil {
		if *c.Explode && (c.Style == "" || c.Style == "form") {
			if len(rawVals) == 1 && strings.Contains(rawVals[0], ",") {
				sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' declares explode=true and cannot use comma-delimited values", name))
				return false
			}
		} else if !*c.Explode && len(rawVals) > 1 && c.Style != "pipeDelimited" && c.Style != "spaceDelimited" {
			sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' declares explode=false and rejects repeated query parameters", name))
			return false
		}
	}
	items := rawVals
	if len(items) == 1 && strings.Contains(items[0], ",") && (c.Explode == nil || !*c.Explode) {
		items = strings.Split(items[0], ",")
	}
	if c.MinItems > 0 && uint64(len(items)) < c.MinItems {
		sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' requires at least %d items, received %d", name, c.MinItems, len(items)))
		return false
	}
	if c.MaxItems != nil && uint64(len(items)) > *c.MaxItems {
		sendQueryParamError(w, name, fmt.Sprintf("Query parameter '%s' allows at most %d items, received %d", name, *c.MaxItems, len(items)))
		return false
	}
	itemFormat := c.ItemsFormat
	if itemFormat == "" {
		itemFormat = c.Format
	}
	for _, it := range items {
		if !validateScalarValue(c.ItemsType, itemFormat, c.ItemsEnum, it) {
			sendQueryParamError(w, name, fmt.Sprintf("Query array item '%s' in '%s' failed schema constraint", it, name))
			return false
		}
	}
	return true
}

func validateScalarValue(typ, format string, enum []string, val string) bool {
	switch strings.ToLower(typ) {
	case "integer":
		if !validateIntBoundsStr(format, val) {
			return false
		}
	case "number":
		if _, err := strconv.ParseFloat(val, 64); err != nil {
			return false
		}
	case "boolean":
		lv := strings.ToLower(strings.TrimSpace(val))
		if lv != "true" && lv != "false" && lv != "1" && lv != "0" && lv != "yes" && lv != "no" && lv != "on" && lv != "off" {
			return false
		}
	}
	if format != "" && typ != "integer" && typ != "number" && typ != "boolean" {
		if !ValidateStringFormat(format, val) {
			return false
		}
	}
	if len(enum) > 0 {
		for _, ev := range enum {
			if ev == val {
				return true
			}
		}
		return false
	}
	return true
}

// InjectFormTupleParamsToQuery deserializes style:form explode:false tuple params into r.URL.Query() (RFC 6.261).
func InjectFormTupleParamsToQuery(r *http.Request, tupleParams map[string]bool) {
	if r == nil || len(tupleParams) == 0 {
		return
	}
	q := r.URL.Query()
	changed := false
	for param := range tupleParams {
		rawVal := q.Get(param)
		if rawVal == "" {
			continue
		}
		m, err := DeserializeFormTupleObject(rawVal)
		if err != nil {
			continue
		}
		// The tuple parameter is a serialization of the object, not a field
		// filter: remove it once expanded so it does not filter out records.
		q.Del(param)
		for k, v := range m {
			fullKey := param + "." + k
			if k != "" && !q.Has(fullKey) {
				q.Set(fullKey, fmt.Sprint(v))
				changed = true
			}
		}
	}
	if changed {
		r.URL.RawQuery = q.Encode()
	}
}
