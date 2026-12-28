package app

import "strings"

// matchesJournalSearch performs case-insensitive substring search across path, query, headers, and bodies (RFC 6.154).
func matchesJournalSearch(e RequestJournalEntry, term string) bool {
	if term == "" {
		return true
	}
	if strings.Contains(strings.ToLower(e.Path), term) {
		return true
	}
	if strings.Contains(strings.ToLower(e.Body), term) {
		return true
	}
	if e.Response != nil && strings.Contains(strings.ToLower(e.Response.Body), term) {
		return true
	}
	for k, vs := range e.Query {
		if strings.Contains(strings.ToLower(k), term) {
			return true
		}
		for _, v := range vs {
			if strings.Contains(strings.ToLower(v), term) {
				return true
			}
		}
	}
	for k, vs := range e.Headers {
		if strings.Contains(strings.ToLower(k), term) {
			return true
		}
		for _, v := range vs {
			if strings.Contains(strings.ToLower(v), term) {
				return true
			}
		}
	}
	return false
}
