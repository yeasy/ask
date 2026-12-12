package repository

import "strings"

// SearchRank orders existing matches by name relevance, best first.
// A match outside the name (description or tag) comes last.
func SearchRank(name, keyword string) int {
	if keyword == "" {
		return 0
	}
	name, keyword = strings.ToLower(name), strings.ToLower(keyword)
	switch {
	case name == keyword:
		return 0
	case strings.HasPrefix(name, keyword):
		return 1
	case strings.Contains(name, keyword):
		return 2
	default:
		return 3
	}
}
