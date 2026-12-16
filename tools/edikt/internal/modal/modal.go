// Package modal recognizes the modal words used by rule sentences.
package modal

import (
	"regexp"
	"strings"
)

// Words is the shared modal vocabulary.
var Words = []string{"must", "shall", "should", "may", "required", "forbidden", "never", "always", "cannot", "don't", "do not"}

var (
	tokenRE  = regexp.MustCompile(`[\p{L}\p{N}_]+(?:'[\p{L}\p{N}_]+)*`)
	clauseRE = regexp.MustCompile(`[.!?;:,]|\b(?:but|however|whereas)\b`)
)

// Has reports whether sentence contains a whole modal word or phrase.
func Has(sentence string) bool { return Class(sentence) != "" }

// Class returns the strongest modal force in sentence. A negated permission
// is binding; negation in a different clause does not change a permission.
func Class(sentence string) string {
	sentence = strings.ReplaceAll(strings.ToLower(sentence), "’", "'")
	strength := 0
	for _, clause := range clauseRE.Split(sentence, -1) {
		tokens := tokenRE.FindAllStringIndex(clause, -1)
		for i := range tokens {
			for _, word := range Words {
				parts := strings.Fields(word)
				if i+len(parts) > len(tokens) {
					continue
				}
				matched := true
				for j, part := range parts {
					at := tokens[i+j]
					if clause[at[0]:at[1]] != part {
						matched = false
						break
					}
					if j > 0 && strings.TrimSpace(clause[tokens[i+j-1][1]:at[0]]) != "" {
						matched = false
						break
					}
				}
				if !matched {
					continue
				}
				force := 3
				switch word {
				case "should":
					force = 2
				case "may":
					force = 1
					if i+1 < len(tokens) && clause[tokens[i+1][0]:tokens[i+1][1]] == "not" {
						force = 3
					}
					for _, before := range tokens[:i] {
						if clause[before[0]:before[1]] == "no" {
							force = 3
							break
						}
					}
				}
				strength = max(strength, force)
			}
		}
	}
	return []string{"", "MAY", "SHOULD", "MUST"}[strength]
}
