package sidecar

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Span identifies an occurrence. Lines are 1-indexed; character offsets are
// half-open byte offsets into the whitespace-normalized body.
type Span struct {
	LineStart int
	LineEnd   int
	CharStart int
	CharEnd   int
}

// Locate returns every occurrence, including overlapping ones. Whitespace runs
// collapse to one space; punctuation and markdown markers remain literal.
func Locate(quote, body string) []Span {
	nq := normalizeWS(quote)
	if nq == "" {
		return nil
	}
	var normalized strings.Builder
	var lines []int
	line := 1
	pendingSpace := false
	for off, r := range body {
		if unicode.IsSpace(r) {
			pendingSpace = normalized.Len() > 0
			if r == '\n' {
				line++
			}
			continue
		}
		if pendingSpace {
			normalized.WriteByte(' ')
			lines = append(lines, line)
			pendingSpace = false
		}
		_, width := utf8.DecodeRuneInString(body[off:])
		normalized.WriteString(body[off : off+width])
		for range width {
			lines = append(lines, line)
		}
	}
	doc := normalized.String()
	var matches []Span
	for from := 0; from <= len(doc); {
		idx := strings.Index(doc[from:], nq)
		if idx < 0 {
			break
		}
		start := from + idx
		end := start + len(nq)
		matches = append(matches, Span{LineStart: lines[start], LineEnd: lines[end-1], CharStart: start, CharEnd: end})
		from = start + 1
	}
	return matches
}

// State is a rule's currency in its current parent body.
type State string

const (
	Current       State = "current"
	Stale         State = "stale"
	SourceMissing State = "rule-source-missing"
)

type anchoredRule interface {
	Anchors() []SourceExcerpt
	ruleCarried() bool
	ruleText() string
}

func (d Directive) ruleCarried() bool   { return d.Carried }
func (p Prohibition) ruleCarried() bool { return p.Carried }
func (d Directive) ruleText() string    { return d.Text }
func (p Prohibition) ruleText() string  { return p.Text }

// RuleState judges every anchor. Ambiguity, or an unresolved carried rule,
// requires source review rather than scheduling another extraction.
func RuleState(d anchoredRule, body string) State {
	if isDefaultFallbackExcerpt(Directive{Text: d.ruleText(), SourceExcerpts: d.Anchors()}) {
		return Current
	}
	state := Current
	for _, a := range d.Anchors() {
		n := len(Locate(a.Quote, body))
		if n > 1 || (d.ruleCarried() && n != 1) {
			return SourceMissing
		}
		if n == 0 && strings.TrimSpace(a.Quote) != "" {
			state = Stale
		}
	}
	return state
}
