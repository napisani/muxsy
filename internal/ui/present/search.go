package present

import "strings"

// SearchMatches reports whether any field contains the query's characters
// in order, ignoring case.
func SearchMatches(query string, fields ...string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	for _, field := range fields {
		if containsInOrder(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

func containsInOrder(field, query string) bool {
	for _, char := range query {
		_, rest, found := strings.Cut(field, string(char))
		if !found {
			return false
		}
		field = rest
	}
	return true
}
