package runtime

import "strings"

// TokenizeMacroArgs splits expression into tokens preserving quotes and parentheses.
func TokenizeMacroArgs(expr string) []string {
	var tokens []string
	var cur strings.Builder
	inQuote := rune(0)
	parenDepth := 0

	for _, ch := range expr {
		switch {
		case (ch == '"' || ch == '\'') && parenDepth == 0:
			if inQuote == ch {
				inQuote = 0
			} else if inQuote == 0 {
				inQuote = ch
			}
			cur.WriteRune(ch)
		case inQuote != 0:
			cur.WriteRune(ch)
		case ch == '(':
			parenDepth++
			cur.WriteRune(ch)
		case ch == ')':
			if parenDepth > 0 {
				parenDepth--
			}
			cur.WriteRune(ch)
		case (ch == ' ' || ch == '\t') && parenDepth == 0:
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(ch)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func splitCommaArgs(s string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := rune(0)
	parenDepth := 0
	for _, ch := range s {
		switch {
		case (ch == '"' || ch == '\'') && parenDepth == 0:
			if inQuote == ch {
				inQuote = 0
			} else if inQuote == 0 {
				inQuote = ch
			}
			cur.WriteRune(ch)
		case inQuote != 0:
			cur.WriteRune(ch)
		case ch == '(':
			parenDepth++
			cur.WriteRune(ch)
		case ch == ')':
			if parenDepth > 0 {
				parenDepth--
			}
			cur.WriteRune(ch)
		case ch == ',' && parenDepth == 0:
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(ch)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, strings.TrimSpace(cur.String()))
	}
	return parts
}
