package sidecar

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// AutoRepairAnchors attempts to repair stale line/column anchors in each
// directive and prohibition by re-scanning the source document text.
//
// Strategy (quote-primary, line-secondary):
//  1. If SourceExcerpt.Quote is non-empty, scan sourceLines for an exact
//     substring match. When a unique match is found, update LineStart (and
//     LineEnd when it was previously a single-line anchor) to that line.
//  2. When multiple lines match the quote, pick the one closest to the
//     existing LineStart (line-secondary tiebreaker). This disambiguates
//     repeated phrases that share a common prefix.
//  3. If no line matches, fall back to the existing LineStart when it is
//     in range — leave the anchor untouched.
//
// This is a pure-Go deterministic function — no LLM dispatch.
//
// Motivating case: ADR-038 directive[40..42] — three directives sharing a  // edikt-guard:allow
// common SourceExcerpt prefix caused the LLM to re-anchor all three to the
// first occurrence. AutoRepairAnchors resolves this by disambiguating with
// the existing LineStart as a tiebreaker when multiple quote matches exist,
// so the deterministic repair preserves the original ordering instead of
// collapsing onto the first match.
//
// Returns the number of anchors that were updated.
func AutoRepairAnchors(sc *Sidecar, sourceLines []string) int {
	if sc == nil || sc.SchemaVersion == SchemaVersionV3 {
		return 0
	}
	repaired := 0
	for i := range sc.Directives {
		d := &sc.Directives[i]
		for ai := range sc.Directives[i].SourceExcerpts {
			if repairExcerpt(&sc.Directives[i].SourceExcerpts[ai], sourceLines) {
				repaired++
			}
		}
		if repairExcerpt(&d.SourceExcerpt, sourceLines) {
			repaired++
		}
	}
	for i := range sc.Prohibitions {
		p := &sc.Prohibitions[i]
		for ai := range sc.Prohibitions[i].SourceExcerpts {
			if repairExcerpt(&sc.Prohibitions[i].SourceExcerpts[ai], sourceLines) {
				repaired++
			}
		}
		if repairExcerpt(&p.SourceExcerpt, sourceLines) {
			repaired++
		}
	}
	return repaired
}

// anchorMatch is one candidate location for a quote in the source.
type anchorMatch struct {
	start int // 1-indexed first line
	end   int // 1-indexed last line
}

// repairExcerpt applies the quote-primary, line-secondary strategy to a
// single SourceExcerpt. Returns true when LineStart/LineEnd were updated.
//
// Matching runs in two passes:
//  1. exact single-line containment (the original strategy);
//  2. whitespace-normalized scan across multi-line windows — extractor
//     quotes are frequently not byte-exact (wrapped lines joined into one
//     string, bullets/indentation stripped), and without this pass the
//     whole class fell through to LLM re-dispatch on every compile.
func repairExcerpt(se *SourceExcerpt, sourceLines []string) bool {
	quote := strings.TrimSpace(se.Quote)
	if quote == "" {
		// No data to repair from — quote-absent fallthrough.
		return false
	}
	// Pass 1: every line (1-indexed) that contains the quote verbatim.
	var matches []anchorMatch
	for idx, line := range sourceLines {
		if strings.Contains(line, quote) {
			matches = append(matches, anchorMatch{start: idx + 1, end: idx + 1})
		}
	}
	// Pass 2: whitespace-normalized multi-line scan.
	if len(matches) == 0 {
		matches = findNormalizedMatches(quote, sourceLines)
	}
	if len(matches) == 0 {
		// Quote absent from document — no-op, preserve existing anchor.
		return false
	}
	// Line-secondary tiebreaker: pick the match closest to the existing
	// LineStart. On ties (equidistant matches above/below current
	// LineStart), prefer the earlier line for determinism.
	pick := matches[0]
	bestDelta := absInt(matches[0].start - se.LineStart)
	for _, m := range matches[1:] {
		delta := absInt(m.start - se.LineStart)
		if delta < bestDelta {
			bestDelta = delta
			pick = m
		}
	}
	// Single-line exact matches preserve the recorded span shape (a
	// multi-line span that drifted as a block shifts wholesale);
	// normalized matches carry their own measured end line.
	newStart, newEnd := pick.start, pick.end
	if pick.start == pick.end && se.LineEnd > se.LineStart {
		newEnd = pick.start + (se.LineEnd - se.LineStart)
	}
	if newEnd > len(sourceLines) {
		newEnd = len(sourceLines)
	}
	changed := false
	if newStart != se.LineStart || newEnd != se.LineEnd {
		se.LineStart = newStart
		se.LineEnd = newEnd
		changed = true
	}
	// A repaired anchor is byte-exact, not merely relocated (ADR-056, D46
	// (b)): when the passage was found only by normalised match — a wrapped
	// line joined, a bullet stripped, whitespace collapsed — the quote was
	// reconstructed, and the same mechanical step that fixes the range copies
	// the file's own bytes into the quote. This is the one place a quote is
	// rewritten without an extraction, and it only ever writes what the file
	// says at the lines the anchor now points to.
	//
	// It copies the MATCHED SPAN, not the whole lines (#7, c3-b). A matched
	// line that carries a second sentence used to hand that sentence to the
	// quote too, so the anchor claimed prose the directive was never grounded
	// in. The whole passage is the fallback only when the span is not unique
	// inside the range — then no single span can be named without guessing.
	passage := strings.Join(sourceLines[se.LineStart-1:se.LineEnd], "\n")
	if !strings.Contains(passage, se.Quote) {
		if span, ok := canonicalSliceInRange(passage, quote); ok {
			se.Quote = span
		} else {
			se.Quote = passage
		}
		changed = true
	}
	return changed
}

// canonicalSliceInRange returns the raw bytes of passage whose whitespace-
// normalised form equals the normalised quote, when that occurrence is unique.
//
// Normalisation is normalizeWS's: every run of Unicode whitespace (newlines
// included) collapses to one space, leading and trailing whitespace dropped.
// The normalised passage is built with a byte-offset map back to the raw
// passage, so the span's start and end land on the raw offsets of its first
// and last non-space runes. Both ends are rune boundaries by construction:
// the start is a rune's first byte and the end is one past a rune's last
// byte, so a multibyte character on either edge is never split.
//
// ok is false when the quote normalises to nothing, does not occur, or occurs
// more than once (overlapping occurrences count) — the caller then keeps its
// own fallback rather than picking one of several spans.
func canonicalSliceInRange(passage, quote string) (string, bool) {
	nq := normalizeWS(quote)
	if nq == "" {
		return "", false
	}
	var norm strings.Builder
	rawAt := make([]int, 0, len(passage)) // rawAt[i] = raw offset of normalised byte i
	pendingSpace := -1                    // raw offset of the whitespace run awaiting emission
	for off, r := range passage {
		if unicode.IsSpace(r) {
			if pendingSpace < 0 {
				pendingSpace = off
			}
			continue
		}
		if pendingSpace >= 0 && norm.Len() > 0 {
			norm.WriteByte(' ')
			rawAt = append(rawAt, pendingSpace)
		}
		pendingSpace = -1
		// The width the range loop advanced by, not RuneLen(r): an invalid
		// byte arrives as utf8.RuneError (RuneLen 3) but occupies one byte.
		_, w := utf8.DecodeRuneInString(passage[off:])
		norm.WriteString(passage[off : off+w])
		for b := 0; b < w; b++ {
			rawAt = append(rawAt, off+b)
		}
	}
	doc := norm.String()
	first := strings.Index(doc, nq)
	if first < 0 {
		return "", false
	}
	if strings.Contains(doc[first+1:], nq) {
		return "", false
	}
	start := rawAt[first]
	end := rawAt[first+len(nq)-1] + 1
	return passage[start:end], true
}

// QuotePresent reports whether a normalized quote occurs anywhere in the parent.
// An empty quote carries no passage and is never present.
func QuotePresent(quote string, lines []string) bool {
	return len(Locate(quote, strings.Join(lines, "\n"))) > 0
}

// normalizeWS collapses every run of whitespace into a single space and
// trims the result.
func normalizeWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// findNormalizedMatches retains the repair helper's line-only projection.
func findNormalizedMatches(quote string, sourceLines []string) []anchorMatch {
	var matches []anchorMatch
	for _, span := range Locate(quote, strings.Join(sourceLines, "\n")) {
		matches = append(matches, anchorMatch{start: span.LineStart, end: span.LineEnd})
	}
	return matches
}

// IsStale reports whether a rule's quote disappeared from the parent.
// SourceMissing requires review and does not schedule extraction.
func IsStale(sc *Sidecar, sourceLines []string) bool {
	if sc == nil {
		return false
	}
	if sc.MigrationPreserved != nil {
		return true
	}
	body := strings.Join(sourceLines, "\n")
	for _, d := range sc.Directives {
		if RuleState(d, body) == Stale {
			return true
		}
	}
	for _, p := range sc.Prohibitions {
		if RuleState(p, body) == Stale {
			return true
		}
	}
	return false
}

// Empty anchors remain unmeasured, as with the legacy fallback.
func excerptStale(se SourceExcerpt, sourceLines []string) bool {
	return strings.TrimSpace(se.Quote) != "" && len(Locate(se.Quote, strings.Join(sourceLines, "\n"))) == 0
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// IsStale reads the parent and reports the first stale rule.
func (s *Sidecar) IsStale(projectRoot string) (bool, string, error) {
	if s.MigrationPreserved != nil {
		return true, "migration-preserved baseline awaiting first canonical extraction", nil
	}
	path := s.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(projectRoot, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, "", fmt.Errorf("read parent %s: %w", path, err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, d := range s.Directives {
		if stale, ai := AnyAnchorStale(d, lines); stale {
			return true, fmt.Sprintf("directive[%d].anchor[%d]: quote not found in parent", i, ai), nil
		}
	}
	for i, p := range s.Prohibitions {
		if stale, ai := AnyAnchorStale(Directive{Text: p.Text, Carried: p.Carried, SourceExcerpts: p.Anchors()}, lines); stale {
			return true, fmt.Sprintf("prohibition[%d].anchor[%d]: quote not found in parent", i, ai), nil
		}
	}
	return false, "", nil
}

// isDefaultFallbackExcerpt reports whether d's source_excerpt looks like the
// "no anchor available" default produced by migrate's findDirectiveSource
// when sentinel text didn't anchor to differently-phrased prose. Two shapes:
//
// 1. Full-fallback: line_start == line_end == 1 AND quote == directive text
// (when directive text ≤ 200 chars; migrate writes it verbatim).
// 2. Truncated-fallback: line_start == line_end == 1 AND len(quote) == 200
// AND directive text starts with quote (when directive text > 200 chars
// migrate truncates the quote to fit the schema's source_excerpt bounds).
//
// Both patterns have no real source anchor, so drift detection is undefined
// and we skip it. See applyArtifact in tools/edikt/cmd/migrate_sidecars.go.
func isDefaultFallbackExcerpt(d Directive) bool {
	// Ported to v2: a directive is a fallback only when EVERY anchor is one.
	// Judging by the first anchor alone would let a genuine second anchor be
	// discarded because the first happened to be a migrate fallback, which is
	// precisely the context-loss the multi-anchor shape exists to prevent.
	anchors := d.Anchors()
	if len(anchors) == 0 {
		return false
	}
	for _, se := range anchors {
		if !excerptIsFallback(se, d.Text) {
			return false
		}
	}
	return true
}

// excerptIsFallback is the single-anchor form of the fallback test. Both v1 and
// v2 route through it, so the two shapes cannot be judged differently.
func excerptIsFallback(se SourceExcerpt, text string) bool {
	if se.LineStart != 1 || se.LineEnd != 1 {
		return false
	}
	q := strings.TrimSpace(se.Quote)
	t := strings.TrimSpace(text)
	if q == t {
		return true
	}
	if len(se.Quote) == 200 && strings.HasPrefix(text, se.Quote) {
		return true
	}
	return false
}

// AnyAnchorStale reports whether ANY anchor of the directive no longer matches
// the parent prose, and which one.
//
// ANY, not all: a directive grounded in three spans is wrong the moment one of
// them stops matching, because the rule depended on that span. Requiring all
// anchors to break before reporting drift would silently downgrade a real
// defect in proportion to how well-anchored the directive was — the better the
// extraction, the quieter the alarm.
//
// Returns (false, -1) when the directive has no anchors: that is UNMEASURED,
// and callers must not read it as "not stale" (INV-013).  edikt-guard:allow
func AnyAnchorStale(d Directive, sourceLines []string) (bool, int) {
	if RuleState(d, strings.Join(sourceLines, "\n")) != Stale {
		return false, -1
	}
	for i, se := range d.Anchors() {
		if excerptStale(se, sourceLines) {
			return true, i
		}
	}
	return false, -1
}
