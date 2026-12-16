package sidecar

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/modal"
)

// RuleFinding is a report-only wording finding. No-modal sources are aggregated
// into one record finding with Count; other findings name a rule or sentence.
type RuleFinding struct {
	Class  string
	RuleID string
	Line   int
	Quote  string
	Count  int
}

func (f RuleFinding) String() string {
	if f.Class == "no-modal-source" {
		return fmt.Sprintf("no-modal-source: %d directives", f.Count)
	}
	if f.RuleID != "" {
		return f.Class + " " + f.RuleID
	}
	return fmt.Sprintf("%s line %d: %s", f.Class, f.Line, f.Quote)
}

var (
	negatorRE     = regexp.MustCompile(`(?i)\b(no|none|not|never|cannot|don't|forbidden)\b`)
	carveoutRE    = regexp.MustCompile(`(?i)\b(except|unless|only when)\b|(?m)^[ \t]*##[ \t]+Exceptions(?:[ \t]+#+)?[ \t]*$`)
	sentenceEndRE = regexp.MustCompile(`[.!?](?:\s+|$)`)
)

var qualifiers = []string{"No exceptions.", "in all cases", "without exception", "under any circumstances"}
var sourceMarkers = []string{"every", "all", "each", "any", "no", "none", "only", "except", "unless", "without", "only when", "other than"}

func markerRegexp(marker string) *regexp.Regexp {
	suffix := `\b`
	if strings.HasSuffix(marker, ".") {
		suffix = ""
	}
	return regexp.MustCompile(`(?i)\b` + strings.ReplaceAll(regexp.QuoteMeta(marker), " ", `\s+`) + suffix)
}

func hasMarker(text, marker string) bool {
	return markerRegexp(marker).MatchString(text)
}

func negations(text string) int {
	// Absolute qualifiers describe scope, not the polarity of the obligation.
	// Use the same phrase matching as the unsupported-qualifier check.
	for _, qualifier := range qualifiers {
		text = markerRegexp(qualifier).ReplaceAllString(text, " ")
	}
	return len(negatorRE.FindAllString(strings.ReplaceAll(text, "’", "'"), -1))
}

// RuleSectionAt reports whether a span lies wholly in the class's normative
// section. Fenced headings do not change the enclosing section.
func RuleSectionAt(body, kind string, span Span) bool {
	target := ""
	switch kind {
	case KindADR:
		target = "Decision"
	case KindInvariant:
		target = "Statement"
	default:
		return false
	}
	section, fence := "", ""
	for i, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			if fence == "" {
				fence = line[:3]
			} else if fence == line[:3] {
				fence = ""
			}
		} else if fence == "" {
			if strings.HasPrefix(line, "# ") {
				section = ""
			}
			if strings.HasPrefix(line, "## ") {
				section = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(line[3:]), "#"))
			}
		}
		if i+1 >= span.LineStart && i+1 <= span.LineEnd && section != target {
			return false
		}
		if i+1 == span.LineEnd {
			return section == target
		}
	}
	return false
}

// IsRuleSentence uses modal wording anywhere or the first quote's location in
// the record's normative section. It is shared by minting and wording checks.
func IsRuleSentence(d Directive, body, kind string) bool {
	for _, a := range d.Anchors() {
		if modal.Has(a.Quote) {
			return true
		}
	}
	a := d.Anchors()
	if len(a) == 0 {
		return false
	}
	found := Locate(a[0].Quote, body)
	return len(found) == 1 && RuleSectionAt(body, kind, found[0])
}

func ruleKind(sc *Sidecar) string {
	path := strings.ReplaceAll(sc.Path, "\\", "/")
	name := path[strings.LastIndex(path, "/")+1:]
	switch {
	case strings.HasPrefix(name, "ADR-"), strings.Contains(path, "/decisions/"):
		return KindADR
	case strings.HasPrefix(name, "INV-"), strings.Contains(path, "/invariants/"):
		return KindInvariant
	default:
		return KindGuideline
	}
}

// CheckRules compares all anchored v3 rules with their source, then measures
// uncovered modal sentences. It does not mutate the sidecar or gate a restore.
func CheckRules(sc *Sidecar, body string) []RuleFinding {
	if sc == nil || sc.SchemaVersion != SchemaVersionV3 {
		return nil
	}
	kind := ruleKind(sc)
	var findings []RuleFinding
	noModal := 0
	var covered []Span
	check := func(id, text string, anchors []SourceExcerpt, directive bool) {
		quotes := make([]string, 0, len(anchors))
		for _, a := range anchors {
			quotes = append(quotes, a.Quote)
			spans := Locate(a.Quote, body)
			if len(spans) == 1 {
				covered = append(covered, spans[0])
			}
		}
		source := strings.Join(quotes, "\n")
		if directive && !IsRuleSentence(Directive{SourceExcerpts: anchors}, body, kind) {
			noModal++
		}
		add := func(class string) { findings = append(findings, RuleFinding{Class: class, RuleID: id, Count: 1}) }
		text = StripRefTail(text)
		if negations(text) != negations(source) {
			add("polarity-flip")
		}
		if modal.Class(text) != modal.Class(source) {
			add("modal-strength")
		}
		for _, q := range qualifiers {
			if hasMarker(text, q) && (modal.Class(source) != "MUST" || carveoutRE.MatchString(body) || carveoutRE.MatchString(source)) {
				add("unsupported-qualifier")
				break
			}
		}
		for _, marker := range sourceMarkers {
			if !hasMarker(source, marker) || hasMarker(text, marker) {
				continue
			}
			if (marker == "no" || marker == "none") && modal.Class(text) == "MUST" && negations(text) >= negations(source) {
				continue
			}
			add("dropped-marker")
			break
		}
	}
	for _, d := range sc.Directives {
		check(d.ID, d.Text, d.Anchors(), true)
	}
	for _, p := range sc.Prohibitions {
		check(p.ID, p.Text, p.Anchors(), false)
	}
	if noModal > 0 {
		findings = append([]RuleFinding{{Class: "no-modal-source", Count: noModal}}, findings...)
	}
	for _, s := range uncoveredSentences(body, kind, covered) {
		findings = append(findings, RuleFinding{Class: "uncovered-modal-line", Line: s.LineStart, Quote: s.quote, Count: 1})
	}
	return findings
}

type ruleSentenceSpan struct {
	Span
	quote string
}

func uncoveredSentences(body, kind string, covered []Span) []ruleSentenceSpan {
	var out []ruleSentenceSpan
	section, fence := "", ""
	var paragraph []string
	start, end := 0, 0
	seen := map[int]bool{}
	flush := func() {
		text := strings.Join(paragraph, " ")
		paragraph = nil
		from := 0
		ends := sentenceEndRE.FindAllStringIndex(text, -1)
		ends = append(ends, []int{len(text), len(text)})
		for _, at := range ends {
			sentence := strings.TrimSpace(text[from:at[1]])
			from = at[1]
			sentence = strings.TrimLeft(sentence, "-*+> \t")
			if !modal.Has(sentence) {
				continue
			}
			for _, span := range Locate(sentence, body) {
				if span.LineStart < start || span.LineEnd > end || seen[span.CharStart] {
					continue
				}
				seen[span.CharStart] = true
				found := false
				for _, a := range covered {
					if a.CharStart <= span.CharStart && a.CharEnd >= span.CharEnd {
						found = true
						break
					}
				}
				if !found {
					out = append(out, ruleSentenceSpan{span, sentence})
				}
			}
		}
	}
	frontmatter := strings.HasPrefix(body, "---\n")
	for i, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if frontmatter {
			if i > 0 && trim == "---" {
				frontmatter = false
			}
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			flush()
			if fence == "" {
				fence = trim[:3]
			} else if fence == trim[:3] {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if strings.HasPrefix(trim, "#") {
			flush()
			if strings.HasPrefix(trim, "# ") {
				section = ""
			}
			if strings.HasPrefix(trim, "## ") {
				section = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(trim[3:]), "#"))
			}
			continue
		}
		if trim == "" {
			flush()
			continue
		}
		if kind != KindGuideline && section != "Decision" && section != "Statement" && section != "Enforcement" {
			continue
		}
		if len(paragraph) == 0 {
			start = i + 1
		}
		end = i + 1
		paragraph = append(paragraph, trim)
	}
	flush()
	return out
}
