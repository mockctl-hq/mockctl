package runtime

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	maxRegexCacheEntries = 1000
	regexExecTimeout     = 5 * time.Millisecond
)

var (
	kebabRegex1  = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	kebabRegex2  = regexp.MustCompile(`([A-Z]+)([A-Z][a-z0-9])`)
	slugNonAlpha = regexp.MustCompile(`[^a-z0-9]+`)
)

func getCompiledRegex(pattern string) (*regexp.Regexp, error) {
	return defaultMacroState.compiledRegex(pattern)
}

func runRegexWithTimeout[T any](fn func() T, fallback T) T {
	ch := make(chan T, 1)
	go func() {
		ch <- fn()
	}()
	timer := time.NewTimer(regexExecTimeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res
	case <-timer.C:
		return fallback
	}
}

// StringSlugify converts strings to clean, URL-friendly kebab-slugs.
func StringSlugify(s string) string {
	s = strings.ToLower(s)
	// Strip common diacritics
	s = stripDiacritics(s)
	// Replace non-alphanumeric with hyphen
	s = slugNonAlpha.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// StringTruncate cuts a string to maxLen runes and appends suffix if truncated.
func StringTruncate(s string, maxLen int, suffix string) string {
	if maxLen < 0 {
		maxLen = 0
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + suffix
}

// StringKebab converts camelCase/snake_case/PascalCase to kebab-case.
func StringKebab(s string) string {
	s = strings.Join(strings.Fields(s), "-")
	s = strings.ReplaceAll(s, "_", "-")
	s = kebabRegex2.ReplaceAllString(s, "${1}-${2}")
	s = kebabRegex1.ReplaceAllString(s, "${1}-${2}")
	return strings.ToLower(strings.Trim(s, "-"))
}

// StringSnake converts camelCase/kebab-case/PascalCase to snake_case.
func StringSnake(s string) string {
	s = strings.Join(strings.Fields(s), "_")
	s = strings.ReplaceAll(s, "-", "_")
	s = kebabRegex2.ReplaceAllString(s, "${1}_${2}")
	s = kebabRegex1.ReplaceAllString(s, "${1}_${2}")
	return strings.ToLower(strings.Trim(s, "_"))
}

// StringCamel converts snake_case/kebab-case/PascalCase/camelCase to camelCase.
func StringCamel(s string) string {
	s = kebabRegex2.ReplaceAllString(s, "${1} ${2}")
	s = kebabRegex1.ReplaceAllString(s, "${1} ${2}")
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '_' || r == '-' || r == ' '
	})
	if len(parts) == 0 {
		return ""
	}
	res := strings.ToLower(parts[0])
	for i := 1; i < len(parts); i++ {
		r := []rune(parts[i])
		if len(r) > 0 {
			res += string(unicode.ToUpper(r[0])) + strings.ToLower(string(r[1:]))
		}
	}
	return res
}

// StringTitle capitalizes the first character of each word.
func StringTitle(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		r := []rune(w)
		if len(r) > 0 {
			words[i] = string(unicode.ToUpper(r[0])) + strings.ToLower(string(r[1:]))
		}
	}
	return strings.Join(words, " ")
}

// URLEncode escapes characters per RFC 3986.
func URLEncode(s string) string {
	return url.QueryEscape(s)
}

// URLDecode unescapes percent-encoded strings.
func URLDecode(s string) string {
	dec, err := url.QueryUnescape(s)
	if err != nil {
		return s
	}
	return dec
}

// URLParam constructs key=value with percent-encoding.
func URLParam(k, v string) string {
	return url.QueryEscape(k) + "=" + url.QueryEscape(v)
}

// RegexReplace substitutes regex matches within a 5ms timeout guard.
func RegexReplace(pattern, repl, input string) string {
	return defaultMacroState.RegexReplace(pattern, repl, input)
}

// RegexReplace substitutes regex matches within a 5ms timeout guard using this state's regex cache.
func (s *MacroState) RegexReplace(pattern, repl, input string) string {
	re, err := stateOrDefault(s).compiledRegex(pattern)
	if err != nil {
		return input
	}
	return runRegexWithTimeout(func() string {
		return re.ReplaceAllString(input, repl)
	}, input)
}

// RegexMatch returns whether input matches the regex within a 5ms timeout guard.
func RegexMatch(pattern, input string) bool {
	return defaultMacroState.RegexMatch(pattern, input)
}

// RegexMatch returns whether input matches the regex within a 5ms timeout guard using this state's regex cache.
func (s *MacroState) RegexMatch(pattern, input string) bool {
	re, err := stateOrDefault(s).compiledRegex(pattern)
	if err != nil {
		return false
	}
	return runRegexWithTimeout(func() bool {
		return re.MatchString(input)
	}, false)
}

// RegexFind extracts capture group substrings within a 5ms timeout guard.
func RegexFind(pattern string, captureIndex int, input string) string {
	return defaultMacroState.RegexFind(pattern, captureIndex, input)
}

// RegexFind extracts capture group substrings within a 5ms timeout guard using this state's regex cache.
func (s *MacroState) RegexFind(pattern string, captureIndex int, input string) string {
	re, err := stateOrDefault(s).compiledRegex(pattern)
	if err != nil {
		return ""
	}
	return runRegexWithTimeout(func() string {
		matches := re.FindStringSubmatch(input)
		if captureIndex >= 0 && captureIndex < len(matches) {
			return matches[captureIndex]
		}
		return ""
	}, "")
}

func stripDiacritics(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r >= 'à' && r <= 'å':
			sb.WriteRune('a')
		case r >= 'è' && r <= 'ë':
			sb.WriteRune('e')
		case r >= 'ì' && r <= 'ï':
			sb.WriteRune('i')
		case r >= 'ò' && r <= 'ö':
			sb.WriteRune('o')
		case r >= 'ù' && r <= 'ü':
			sb.WriteRune('u')
		case r == 'ñ':
			sb.WriteRune('n')
		case r == 'ç':
			sb.WriteRune('c')
		default:
			if r <= unicode.MaxASCII {
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}
