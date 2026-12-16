package phaseb

import (
	"cmp"
	"slices"
	"strings"
)

// topicRoute summarizes only declared globs. Patterns precede roots so a
// leading wildcard remains visible even when the route needs truncation.
func topicRoute(globs []string) (roots, patterns []string, more int) {
	globs = dedupeStrings(globs)
	slices.Sort(globs)
	for _, glob := range globs {
		root := glob
		if wildcard := strings.IndexAny(glob, "*?[{"); wildcard >= 0 {
			root = glob[:strings.LastIndex(glob[:wildcard], "/")+1]
		}
		if root == "" {
			patterns = append(patterns, glob)
		} else {
			roots = appendUnique(roots, root)
		}
	}
	// A slash boundary prevents a literal file or sibling prefix from
	// swallowing a distinct root (for example src/a and src/abc/).
	contains := func(parent, child string) bool {
		return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
	}
	var outer []string
	for _, root := range roots {
		nested := false
		for _, other := range roots {
			if other != root && contains(other, root) {
				nested = true
				break
			}
		}
		if !nested {
			outer = append(outer, root)
		}
	}
	roots = outer
	coverage := make(map[string]int, len(roots))
	for _, root := range roots {
		for _, glob := range globs {
			if contains(root, glob) {
				coverage[root]++
			}
		}
	}
	slices.SortFunc(roots, func(a, b string) int {
		return cmp.Or(cmp.Compare(coverage[b], coverage[a]), strings.Compare(a, b))
	})
	more = max(0, len(patterns)+len(roots)-4)
	patterns = patterns[:min(4, len(patterns))]
	roots = roots[:min(4-len(patterns), len(roots))]
	return roots, patterns, more
}
