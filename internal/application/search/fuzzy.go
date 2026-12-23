package search

import (
	"slices"
	"strings"
	"unicode"
)

// Fuzzy scores how well pattern matches text as a case-insensitive
// subsequence. Consecutive letters and word starts score higher; ok is false
// when some letter is missing.
func Fuzzy(pattern, text string) (score int, ok bool) {
	p := []rune(strings.ToLower(strings.Join(strings.Fields(pattern), "")))
	if len(p) == 0 {
		return 0, true
	}
	t := []rune(strings.ToLower(text))
	// Any match may start late; try each start and keep the best.
	best, found := 0, false
	for start := range t {
		if t[start] != p[0] {
			continue
		}
		s, matched, last := 0, 0, start-2
		for i := start; i < len(t) && matched < len(p); i++ {
			if t[i] != p[matched] {
				continue
			}
			s++
			if i == last+1 {
				s += 4
			}
			if i == 0 || !unicode.IsLetter(t[i-1]) && !unicode.IsDigit(t[i-1]) {
				s += 6
			}
			last = i
			matched++
		}
		if matched == len(p) {
			if s = s*100 - len(t); !found || s > best {
				best, found = s, true
			}
		}
	}
	return best, found
}

// Rank returns the items whose text matches pattern, best first. Equal scores,
// and every item when pattern is empty, keep their given order.
func Rank[T any](pattern string, items []T, text func(T) string) []T {
	type scored struct {
		item  T
		score int
	}
	var hits []scored
	for _, it := range items {
		if s, ok := Fuzzy(pattern, text(it)); ok {
			hits = append(hits, scored{it, s})
		}
	}
	slices.SortStableFunc(hits, func(a, b scored) int { return b.score - a.score })
	out := make([]T, len(hits))
	for i, h := range hits {
		out[i] = h.item
	}
	return out
}
