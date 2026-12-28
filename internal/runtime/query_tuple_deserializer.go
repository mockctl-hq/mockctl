package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// DeserializeFormTupleObject splits an RFC 6570 style: form, explode: false parameter
// into an object map. E.g. "status,active,priority,high" -> {"status": "active", "priority": "high"}.
// Returns the deserialized object, and an error if token count is odd.
func DeserializeFormTupleObject(val string) (map[string]any, error) {
	val = strings.TrimSpace(val)
	if val == "" {
		return make(map[string]any), nil
	}
	tokens := strings.Split(val, ",")

	// Key=value tuple form: "role=admin,dept=eng".
	allKV := true
	for _, tok := range tokens {
		if !strings.Contains(tok, "=") {
			allKV = false
			break
		}
	}
	if allKV {
		res := make(map[string]any, len(tokens))
		for _, tok := range tokens {
			kv := strings.SplitN(tok, "=", 2)
			res[strings.TrimSpace(kv[0])] = coerceTupleScalar(strings.TrimSpace(kv[1]))
		}
		return res, nil
	}

	if len(tokens)%2 != 0 {
		return nil, fmt.Errorf("odd token count (%d)", len(tokens))
	}

	res := make(map[string]any, len(tokens)/2)
	for i := 0; i < len(tokens); i += 2 {
		res[strings.TrimSpace(tokens[i])] = coerceTupleScalar(strings.TrimSpace(tokens[i+1]))
	}
	return res, nil
}

func coerceTupleScalar(v string) any {
	if b, err := strconv.ParseBool(v); err == nil {
		return b
	}
	if num, err := strconv.ParseInt(v, 10, 64); err == nil {
		return num
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f
	}
	return v
}

// CheckStrictFormTupleObjects validates style: form, explode: false query parameters.
func CheckStrictFormTupleObjects(w http.ResponseWriter, r *http.Request, tupleParams map[string]bool, strict bool) bool {
	if len(tupleParams) == 0 {
		return true
	}
	for param := range tupleParams {
		rawVal := r.URL.Query().Get(param)
		if rawVal == "" {
			continue
		}
		_, err := DeserializeFormTupleObject(rawVal)
		if err != nil && strict {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":     "MALFORMED_QUERY_TUPLE",
				"message":   fmt.Sprintf("Query parameter '%s' contains malformed key-value comma tuple: %s", param, err.Error()),
				"parameter": param,
			})
			return false
		}
	}
	return true
}
