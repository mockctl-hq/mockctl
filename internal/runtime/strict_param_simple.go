package runtime

import (
	"fmt"
	"strconv"
	"strings"
)

func validateSimpleArrayParam(val, itemsType string) error {
	tokens := strings.Split(val, ",")
	if len(tokens) == 0 || (len(tokens) == 1 && strings.TrimSpace(tokens[0]) == "") {
		return fmt.Errorf("expected comma-separated array")
	}
	for _, tok := range tokens {
		trimmed := strings.TrimSpace(tok)
		if trimmed == "" {
			return fmt.Errorf("empty element in comma-separated array")
		}
		switch strings.ToLower(itemsType) {
		case "integer", "int":
			if _, err := strconv.ParseInt(trimmed, 10, 64); err != nil {
				return fmt.Errorf("element %q is not an integer", trimmed)
			}
		case "number", "float", "double":
			if _, err := strconv.ParseFloat(trimmed, 64); err != nil {
				return fmt.Errorf("element %q is not a number", trimmed)
			}
		case "boolean", "bool":
			if trimmed != "true" && trimmed != "false" {
				return fmt.Errorf("element %q is not a boolean", trimmed)
			}
		}
	}
	_ = deserializeSimpleArray(tokens)
	return nil
}

func deserializeSimpleArray(tokens []string) []any {
	out := make([]any, 0, len(tokens))
	for _, t := range tokens {
		trimmed := strings.TrimSpace(t)
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			out = append(out, n)
		} else if f, err := strconv.ParseFloat(trimmed, 64); err == nil {
			out = append(out, f)
		} else {
			out = append(out, trimmed)
		}
	}
	return out
}

func deserializeSimpleObject(tokens []string) map[string]any {
	out := make(map[string]any)
	allPairs := len(tokens) > 0
	for _, tok := range tokens {
		if !strings.Contains(tok, "=") {
			allPairs = false
			break
		}
	}
	if allPairs {
		for _, tok := range tokens {
			kv := strings.SplitN(tok, "=", 2)
			if k := strings.TrimSpace(kv[0]); k != "" {
				out[k] = strings.TrimSpace(kv[1])
			}
		}
		return out
	}
	if len(tokens) > 0 && len(tokens)%2 == 0 {
		for i := 0; i < len(tokens); i += 2 {
			if k := strings.TrimSpace(tokens[i]); k != "" {
				out[k] = strings.TrimSpace(tokens[i+1])
			}
		}
	}
	return out
}
