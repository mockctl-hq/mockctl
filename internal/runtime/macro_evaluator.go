package runtime

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	embeddedMacroRegex = regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	nowOffsetRegex     = regexp.MustCompile(`^\$?(?:timestamp\.now|now)\s*([+-]\s*[\w\.]+)$`)
)

const maxMacroEvalDepth = 16

// EvaluateMacros recursively replaces template macros in a JSON payload up to max depth 16 with cycle safety.
func EvaluateMacros(payload any, reqData map[string]any) any {
	return EvaluateMacrosWithState(defaultMacroState, payload, reqData)
}

// EvaluateMacrosWithState is EvaluateMacros on an explicit per-engine macro state (Batch 4).
func EvaluateMacrosWithState(state *MacroState, payload any, reqData map[string]any) any {
	return evaluateMacrosDepth(stateOrDefault(state), payload, reqData, 0, make(map[uintptr]bool))
}

func evaluateMacrosDepth(state *MacroState, payload any, reqData map[string]any, depth int, visited map[uintptr]bool) any {
	if payload == nil || depth >= maxMacroEvalDepth {
		return payload
	}
	switch v := payload.(type) {
	case string:
		return interpolateStringDepth(state, v, reqData, depth)
	case map[string]any:
		ptr := reflect.ValueOf(v).Pointer()
		if ptr != 0 && visited[ptr] {
			return nil
		}
		if ptr != 0 {
			visited[ptr] = true
			defer delete(visited, ptr)
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		res := make(map[string]any, len(v))
		for _, k := range keys {
			res[k] = evaluateMacrosDepth(state, v[k], reqData, depth+1, visited)
		}
		return res
	case []any:
		res := make([]any, len(v))
		for i, val := range v {
			res[i] = evaluateMacrosDepth(state, val, reqData, depth+1, visited)
		}
		return res
	case []map[string]any:
		res := make([]map[string]any, len(v))
		for i, val := range v {
			if m, ok := evaluateMacrosDepth(state, val, reqData, depth+1, visited).(map[string]any); ok {
				res[i] = m
			}
		}
		return res
	default:
		return v
	}
}

func interpolateStringDepth(state *MacroState, s string, reqData map[string]any, depth int) any {
	if !strings.Contains(s, "{{") || depth >= maxMacroEvalDepth {
		return s
	}

	if strings.Contains(s, "{{#repeat") || strings.Contains(s, "{{#each") {
		s = ProcessBlockMacrosWithState(state, s, reqData)
		trimmed := strings.TrimSpace(s)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			var parsedArr []any
			if err := UnmarshalWithUseNumber([]byte(trimmed), &parsedArr); err == nil {
				return evaluateMacrosDepth(state, parsedArr, reqData, depth+1, make(map[uintptr]bool))
			}
		} else if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			var parsedObj map[string]any
			if err := UnmarshalWithUseNumber([]byte(trimmed), &parsedObj); err == nil {
				return evaluateMacrosDepth(state, parsedObj, reqData, depth+1, make(map[uintptr]bool))
			}
		}
	}

	// Unwrap nested {{... {{...}} ...}} macros inside-out before top-level/embedded pass (RFC 6.325)
	for pass := 0; pass < 8; pass++ {
		if !strings.Contains(s, "{{") {
			return s
		}
		nextS, changed := expandNestedMacrosOnce(state, s, reqData, depth)
		s = nextS
		if !changed {
			break
		}
	}

	trimmed := strings.TrimSpace(s)
	// Single macro spanning whole string - return typed value
	if strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}") &&
		strings.Count(trimmed, "{{") == 1 && strings.Count(trimmed, "}}") == 1 {
		expr := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
		val := evaluateExpressionDepth(state, expr, reqData, depth+1)
		if val == nil {
			return ""
		}
		return val
	}

	// Multiple macros or embedded within string
	return embeddedMacroRegex.ReplaceAllStringFunc(s, func(match string) string {
		expr := strings.TrimSpace(match[2 : len(match)-2])
		val := evaluateExpressionDepth(state, expr, reqData, depth+1)
		if val == nil {
			return ""
		}
		return fmt.Sprintf("%v", val)
	})
}

// EvaluateExpression tokenizes and executes a single macro expression.
func EvaluateExpression(expr string, reqData map[string]any) any {
	return evaluateExpressionDepth(defaultMacroState, expr, reqData, 0)
}

func evaluateExpressionDepth(state *MacroState, expr string, reqData map[string]any, depth int) any {
	if depth >= maxMacroEvalDepth {
		return expr
	}
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return ""
	}

	// Relative time: $now + 7d / $now - 1h / $timestamp.now + 1h
	if m := nowOffsetRegex.FindStringSubmatch(expr); len(m) > 1 {
		offset := strings.ReplaceAll(m[1], " ", "")
		t := TimeAdd(offset)
		if strings.HasPrefix(expr, "$timestamp.now") || strings.HasPrefix(expr, "timestamp.now") {
			return t.Unix()
		}
		return t.Format(time.RFC3339)
	}

	if expr == "$now" || expr == "now" {
		return TimeNow().Format(time.RFC3339)
	}
	if expr == "$timestamp.now" || expr == "timestamp.now" {
		return TimeNow().Unix()
	}

	// Function call syntax: name(arg1, arg2, ...)
	if idx := strings.Index(expr, "("); idx > 0 && strings.HasSuffix(expr, ")") && !strings.Contains(expr[:idx], " ") {
		funcName := strings.TrimSpace(expr[:idx])
		inner := strings.TrimSpace(expr[idx+1 : len(expr)-1])
		var rawParts []string
		if inner != "" {
			rawParts = splitCommaArgs(inner)
		}
		if res, handled := evalLazyMacro(state, funcName, rawParts, reqData, depth); handled {
			return res
		}
		args := make([]any, len(rawParts))
		for i, p := range rawParts {
			args[i] = parseArgDepth(state, strings.TrimSpace(p), reqData, depth)
		}
		return dispatchMacroState(state, funcName, args, reqData)
	}

	tokens := TokenizeMacroArgs(expr)
	if len(tokens) == 0 {
		return ""
	}

	funcName := tokens[0]
	// Handle single variable or no-arg macro
	if len(tokens) == 1 {
		if strings.HasPrefix(funcName, "$request.") || strings.HasPrefix(funcName, "request.") {
			return ResolveRequestPath(reqData, funcName)
		}
		return dispatchMacroState(state, funcName, nil, reqData)
	}

	if res, handled := evalLazyMacro(state, funcName, tokens[1:], reqData, depth); handled {
		return res
	}

	// Evaluate arguments
	args := make([]any, len(tokens)-1)
	for i, tok := range tokens[1:] {
		args[i] = parseArgDepth(state, tok, reqData, depth)
	}

	return dispatchMacroState(state, funcName, args, reqData)
}

func evalLazyMacro(state *MacroState, name string, rawArgs []string, reqData map[string]any, depth int) (any, bool) {
	switch strings.TrimPrefix(name, "$") {
	case "bool.and":
		for _, tok := range rawArgs {
			if !IsTruthy(parseArgDepth(state, strings.TrimSpace(tok), reqData, depth)) {
				return false, true
			}
		}
		return true, true
	case "bool.or":
		for _, tok := range rawArgs {
			if IsTruthy(parseArgDepth(state, strings.TrimSpace(tok), reqData, depth)) {
				return true, true
			}
		}
		return false, true
	case "if":
		if len(rawArgs) == 0 {
			return nil, true
		}
		if IsTruthy(parseArgDepth(state, strings.TrimSpace(rawArgs[0]), reqData, depth)) {
			if len(rawArgs) > 1 {
				return parseArgDepth(state, strings.TrimSpace(rawArgs[1]), reqData, depth), true
			}
			return nil, true
		}
		if len(rawArgs) > 2 {
			return parseArgDepth(state, strings.TrimSpace(rawArgs[2]), reqData, depth), true
		}
		return nil, true
	}
	return nil, false
}

func parseArgDepth(state *MacroState, tok string, reqData map[string]any, depth int) any {
	// Nested expression (expr ...)
	if strings.HasPrefix(tok, "(") && strings.HasSuffix(tok, ")") {
		return evaluateExpressionDepth(state, tok[1:len(tok)-1], reqData, depth+1)
	}
	// Quoted string
	if (strings.HasPrefix(tok, `"`) && strings.HasSuffix(tok, `"`)) ||
		(strings.HasPrefix(tok, `'`) && strings.HasSuffix(tok, `'`)) {
		return tok[1 : len(tok)-1]
	}
	// Boolean literal
	if tok == "true" {
		return true
	}
	if tok == "false" {
		return false
	}
	// Number literal
	if f, err := strconv.ParseFloat(tok, 64); err == nil {
		if i, err := strconv.ParseInt(tok, 10, 64); err == nil && !strings.Contains(tok, ".") {
			return int(i)
		}
		return f
	}
	// Request or variable lookup
	if strings.HasPrefix(tok, "$request.") || strings.HasPrefix(tok, "request.") {
		return ResolveRequestPath(reqData, tok)
	}
	if strings.HasPrefix(tok, "$") {
		if val := ResolveRequestPath(reqData, tok); val != nil {
			return val
		}
	}
	return tok
}
