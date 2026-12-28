package runtime

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	repeatBlockRegex = regexp.MustCompile(`(?s)\{\{#repeat\s+(\d+)\}\}(.*?)\{\{/repeat\}\}`)
	eachBlockRegex   = regexp.MustCompile(`(?s)\{\{#each\s+([^\}]+)\}\}(.*?)\{\{/each\}\}`)
	thisPropRegex    = regexp.MustCompile(`\{\{this\.([a-zA-Z0-9_]+)\}\}`)
)

// ProcessBlockMacros expands {{#repeat N}} and {{#each <ref>}} block template macros (RFC 6.282).
// ProcessBlockMacros expands block macros on the default macro state (legacy).
func ProcessBlockMacros(s string, reqData map[string]any) string {
	return ProcessBlockMacrosWithState(defaultMacroState, s, reqData)
}

// ProcessBlockMacrosWithState expands {{#repeat N}} and {{#each <ref>}} block template macros (RFC 6.282) on an explicit macro state (Batch 4).
func ProcessBlockMacrosWithState(state *MacroState, s string, reqData map[string]any) string {
	state = stateOrDefault(state)
	if !strings.Contains(s, "{{#repeat") && !strings.Contains(s, "{{#each") {
		return s
	}

	// 1. Process {{#repeat N}} ... {{/repeat}}
	s = repeatBlockRegex.ReplaceAllStringFunc(s, func(match string) string {
		sub := repeatBlockRegex.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		count, err := strconv.Atoi(sub[1])
		if err != nil || count <= 0 {
			return ""
		}
		if count > 100 {
			count = 100
		}
		tpl := sub[2]

		var iterations []string
		for i := 0; i < count; i++ {
			iter := tpl
			iter = strings.ReplaceAll(iter, "{{@index}}", strconv.Itoa(i))
			iter = strings.ReplaceAll(iter, "{{@count}}", strconv.Itoa(i+1))
			iter = strings.ReplaceAll(iter, "{{@first}}", strconv.FormatBool(i == 0))
			iter = strings.ReplaceAll(iter, "{{@last}}", strconv.FormatBool(i == count-1))
			iterations = append(iterations, strings.TrimSpace(iter))
		}
		return strings.Join(iterations, ",")
	})

	// 2. Process {{#each <ref>}} ... {{/each}}
	s = eachBlockRegex.ReplaceAllStringFunc(s, func(match string) string {
		sub := eachBlockRegex.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		ref := strings.TrimSpace(sub[1])
		tpl := sub[2]

		rawList := ResolveRequestPath(reqData, ref)
		items := toSlice(rawList)
		if len(items) == 0 {
			return ""
		}
		if len(items) > 100 {
			items = items[:100]
		}

		var iterations []string
		for i, item := range items {
			iter := tpl
			iter = strings.ReplaceAll(iter, "{{@index}}", strconv.Itoa(i))
			iter = strings.ReplaceAll(iter, "{{@count}}", strconv.Itoa(i+1))
			iter = strings.ReplaceAll(iter, "{{@first}}", strconv.FormatBool(i == 0))
			iter = strings.ReplaceAll(iter, "{{@last}}", strconv.FormatBool(i == len(items)-1))

			if m, ok := item.(map[string]any); ok {
				iter = thisPropRegex.ReplaceAllStringFunc(iter, func(pMatch string) string {
					pSub := thisPropRegex.FindStringSubmatch(pMatch)
					if len(pSub) > 1 {
						if val, exists := m[pSub[1]]; exists {
							return fmt.Sprint(val)
						}
					}
					return ""
				})
				jBytes, _ := json.Marshal(m)
				iter = strings.ReplaceAll(iter, "{{this}}", string(jBytes))
			} else {
				iter = strings.ReplaceAll(iter, "{{this}}", fmt.Sprint(item))
			}
			iterations = append(iterations, strings.TrimSpace(iter))
		}
		return strings.Join(iterations, ",")
	})

	return s
}

func expandNestedMacrosOnce(state *MacroState, s string, reqData map[string]any, depth int) (string, bool) {
	locs := embeddedMacroRegex.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return s, false
	}
	var b strings.Builder
	last := 0
	changed := false
	for _, loc := range locs {
		prefix := s[:loc[0]]
		if strings.Count(prefix, "{{") <= strings.Count(prefix, "}}") {
			continue
		}
		b.WriteString(s[last:loc[0]])
		expr := strings.TrimSpace(s[loc[0]+2 : loc[1]-2])
		val := evaluateExpressionDepth(state, expr, reqData, depth+1)
		if val == nil {
			b.WriteString(`""`)
		} else if sv, ok := val.(string); ok {
			if strings.ContainsAny(sv, " \t()\"'") {
				b.WriteString(strconv.Quote(sv))
			} else {
				b.WriteString(sv)
			}
		} else {
			b.WriteString(fmt.Sprintf("%v", val))
		}
		last = loc[1]
		changed = true
	}
	if !changed {
		return s, false
	}
	b.WriteString(s[last:])
	return b.String(), true
}

func toSlice(v any) []any {
	return ToSlice(v)
}
