package present

import (
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// SearchNames is what a person calls session by, matched loosely: its name,
// its host when that is another, and its review's ID.
func SearchNames(session api.Session) []string {
	names := []string{session.Name}
	if session.Ref().Remote() {
		names = append(names, session.Host)
	}
	if id := session.Metadata.Review.ID; id != "" {
		names = append(names, id)
	}
	return names
}

// SearchFacts is what is known about session, matched by FactsMatch: its
// project, line, category, labels and review.
func SearchFacts(session api.Session) []string {
	review := session.Metadata.Review
	return append(LabelFacts(session.Labels), session.Metadata.Project, session.Metadata.Line, session.Category, review.Title, review.Label)
}

// LabelFacts is each label as a person writes it, key=value.
func LabelFacts(labels map[string]string) []string {
	facts := make([]string, 0, len(labels))
	for key, value := range labels {
		facts = append(facts, key+"="+value)
	}
	return facts
}

// FactsMatch reports whether a fact contains query, ignoring case. A title or
// a branch is long enough to hold most short queries' letters in order, so
// facts are not matched as loosely as names.
func FactsMatch(query string, facts []string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	return slices.ContainsFunc(facts, func(fact string) bool { return strings.Contains(strings.ToLower(fact), query) })
}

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
