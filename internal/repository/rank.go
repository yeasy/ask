package repository

import (
	"slices"
	"strings"
	"unicode"
)

// searchWords lowercases s and splits it into words, so "react best
// practices", "react-best-practices" and "React_Best_Practices" are equal.
func searchWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("-_/.,:", r)
	})
}

// MatchSearch reports whether every word of keyword occurs in one of the
// given fields (name, description, tags), in any order.
func MatchSearch(keyword string, fields ...string) bool {
	text := strings.ToLower(strings.Join(fields, "\n"))
	for _, word := range searchWords(keyword) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// SearchRank orders existing matches by name relevance, best first.
// A match outside the name (description or tag) comes last.
func SearchRank(name, keyword string) int {
	words := searchWords(keyword)
	if len(words) == 0 {
		return 0
	}
	name, phrase := strings.Join(searchWords(name), " "), strings.Join(words, " ")
	inName := func(word string) bool { return strings.Contains(name, word) }
	switch {
	case name == phrase:
		return 0
	case strings.HasPrefix(name, phrase):
		return 1
	case strings.Contains(name, phrase):
		return 2
	case !slices.ContainsFunc(words, func(w string) bool { return !inName(w) }):
		return 3
	case slices.ContainsFunc(words, inName):
		return 4
	default:
		return 5
	}
}

// ClosestNames returns up to limit names a typo away from name, best first.
func ClosestNames(name string, names []string, limit int) []string {
	type candidate struct {
		name     string
		distance int
	}
	name = strings.ToLower(name)
	maxDistance := min(max(len(name)/4, 1), 3)
	seen := make(map[string]bool)
	var found []candidate
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		if d := editDistance(name, strings.ToLower(n)); d <= maxDistance {
			found = append(found, candidate{n, d})
		}
	}
	slices.SortFunc(found, func(a, b candidate) int {
		if a.distance != b.distance {
			return a.distance - b.distance
		}
		return strings.Compare(a.name, b.name)
	})
	var result []string
	for _, c := range found[:min(limit, len(found))] {
		result = append(result, c.name)
	}
	return result
}

// editDistance is the number of single-byte insertions, deletions,
// substitutions and adjacent swaps that turn a into b.
func editDistance(a, b string) int {
	var before []int
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		row := make([]int, len(b)+1)
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			row[j] = min(prev[j]+1, row[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				row[j] = min(row[j], before[j-2]+1)
			}
		}
		before, prev = prev, row
	}
	return prev[len(b)]
}
