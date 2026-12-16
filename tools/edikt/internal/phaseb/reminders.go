package phaseb

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

var trailingReminderRef = regexp.MustCompile(`\(ref:[^)]*\)$`)
var reminderTokenSplit = regexp.MustCompile(`[^a-z0-9]+`)

// reminderTokens matches the routing instrument's tokenizer: lowercase,
// remove a trailing reference, then split into a set of ASCII word tokens.
func reminderTokens(text string) map[string]struct{} {
	// Python's \s includes Unicode whitespace and the four information
	// separators. Go's regexp \s is ASCII-only. Leading whitespace before
	// the removed suffix cannot contribute any ASCII word tokens.
	// Python lower() expands dotted capital I; Go's simple case mapping
	// would join the resulting ASCII i to the following token instead.
	text = strings.ReplaceAll(text, "İ", "i\u0307")
	text = strings.TrimRightFunc(strings.ToLower(text), func(r rune) bool {
		return unicode.IsSpace(r) || r >= '\x1c' && r <= '\x1f'
	})
	text = trailingReminderRef.ReplaceAllString(text, "")
	tokens := make(map[string]struct{})
	for _, token := range reminderTokenSplit.Split(text, -1) {
		if token != "" {
			tokens[token] = struct{}{}
		}
	}
	return tokens
}

// writerReminders removes only reminders that restate a directive of this
// record (set Jaccard >= 0.5). Sidecar data remains intact for other readers.
func writerReminders(record *sidecar.Sidecar) []string {
	directives := make([]map[string]struct{}, len(record.Directives))
	for i, directive := range record.Directives {
		directives[i] = reminderTokens(directive.Text)
	}
	var kept []string
	for _, reminder := range record.Reminders {
		tokens := reminderTokens(reminder)
		restating := false
		for _, directive := range directives {
			intersection := 0
			for token := range tokens {
				if _, ok := directive[token]; ok {
					intersection++
				}
			}
			union := len(tokens) + len(directive) - intersection
			if union > 0 && 2*intersection >= union {
				restating = true
				break
			}
		}
		if !restating {
			kept = append(kept, reminder)
		}
	}
	return kept
}
