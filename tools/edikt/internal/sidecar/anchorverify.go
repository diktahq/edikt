package sidecar

import (
	"fmt"
	"strings"
)

// AnchorFault is one anchor that does not verify against the parent prose.
type AnchorFault struct {
	// Kind is "directives" or "prohibitions"; Index is the 0-based position.
	Kind  string
	Index int
	// Anchor is the 0-based position within that item's source_excerpts.
	Anchor int
	// LineStart / LineEnd are the recorded range, reported verbatim so the
	// message names what to look at rather than describing it.
	LineStart int
	LineEnd   int
	// Reason is a single actionable line.
	Reason string
	// Quote names the rejected passage. Actual and Located are retained for
	// consumers of earlier diagnostics; location readers do not populate them.
	Quote   string
	Actual  string
	Located bool

	// Class distinguishes an empty, absent or ambiguous normalized quote.
	Class string

	// Canonical is retained for earlier correction diagnostics. Whitespace
	// differences now pass verification without a replacement quote.
	Canonical string

	// FoundStart / FoundEnd are set only for FaultClassOffByOne: the range
	// the quote actually sits at, measured, so a correction can name it.
	FoundStart int
	FoundEnd   int
}

// Fault classes — AnchorFault.Class.
const (
	// FaultClassAmbiguous: the quote has multiple normalized occurrences.
	FaultClassAmbiguous = "ambiguous"
	// FaultClassEmpty: the quote is blank, or the item has no anchors.
	FaultClassEmpty = "empty"
	// FaultClassRange: the recorded line range cannot be resolved against the
	// parent (before line 1, inverted, or past the last line).
	FaultClassRange = "range"
	// FaultClassOffByOne: the quote is byte-exact one line above or below.
	FaultClassOffByOne = "off-by-one"
	// FaultClassWhitespaceOnly: the words match the recorded range only once
	// whitespace is normalised — reconstructed rather than copied.
	FaultClassWhitespaceOnly = "whitespace-only"
	// FaultClassNotVerbatim: the quote is not at the recorded range at all,
	// even normalised — spliced, paraphrased, or from elsewhere.
	FaultClassNotVerbatim = "not-verbatim"
)

func (f AnchorFault) String() string {
	s := fmt.Sprintf("%s[%d].source_excerpts[%d] (lines %d-%d): %s",
		f.Kind, f.Index, f.Anchor, f.LineStart, f.LineEnd, f.Reason)
	if f.Quote != "" {
		s += fmt.Sprintf("\n      recorded quote: %q", truncateAnchor(f.Quote, 120))
	}
	if f.Located {
		if strings.TrimSpace(f.Actual) == "" {
			s += "\n      actual at those lines: (blank)"
		} else {
			s += fmt.Sprintf("\n      actual at those lines: %q", truncateAnchor(f.Actual, 120))
		}
	}
	return s
}

// AnchorVerification is the measured outcome over one sidecar.
//
// Anchors is the denominator. A report of "0 faults" over 0 anchors is not a
// pass, and Verify's caller can tell the difference because the count travels
// with the verdict (INV-013).  edikt-guard:allow
type AnchorVerification struct {
	Items   int
	Anchors int
	Faults  []AnchorFault
}

// OK reports whether every anchor verified.
func (v AnchorVerification) OK() bool { return len(v.Faults) == 0 }

// VerifyAnchors checks every anchor of every directive and prohibition against
// the parent body.
//
// parentBody is the parent .md's raw content. Every fault is collected — the
// gate names each offending anchor rather than stopping at the first, because
// an extractor that got one range wrong has usually got several.
func VerifyAnchors(sc *Sidecar, parentBody string) AnchorVerification {
	lines := strings.Split(strings.ReplaceAll(parentBody, "\r\n", "\n"), "\n")
	v := AnchorVerification{}

	check := func(kind string, idx int, anchors []SourceExcerpt) {
		v.Items++
		if len(anchors) == 0 {
			v.Faults = append(v.Faults, AnchorFault{
				Kind: kind, Index: idx, Anchor: -1,
				Reason: "no anchors — a directive with zero anchors is ungrounded and cannot be drift-checked",
				Class:  FaultClassEmpty,
			})
			return
		}
		for i, a := range anchors {
			v.Anchors++
			if f, bad := verifyOne(kind, idx, i, a, lines); bad {
				v.Faults = append(v.Faults, f)
			}
		}
	}

	for i := range sc.Directives {
		check("directives", i, sc.Directives[i].Anchors())
	}
	for i := range sc.Prohibitions {
		check("prohibitions", i, sc.Prohibitions[i].Anchors())
	}
	return v
}

func verifyOne(kind string, idx, anchorIdx int, a SourceExcerpt, lines []string) (AnchorFault, bool) {
	f := AnchorFault{Kind: kind, Index: idx, Anchor: anchorIdx, LineStart: a.LineStart, LineEnd: a.LineEnd, Quote: a.Quote}
	if strings.TrimSpace(a.Quote) == "" {
		f.Class = FaultClassEmpty
		f.Reason = "quote is empty"
		return f, true
	}
	spans := Locate(a.Quote, strings.Join(lines, "\n"))
	if len(spans) == 1 {
		return AnchorFault{}, false
	}
	f.Class = FaultClassNotVerbatim
	f.Reason = "quote does not appear in the parent"
	if len(spans) > 1 {
		f.Class = FaultClassAmbiguous
		var ranges []string
		for _, span := range spans {
			ranges = append(ranges, fmt.Sprintf("%d-%d", span.LineStart, span.LineEnd))
		}
		f.Reason = "quote occurs more than once in the parent at lines " + strings.Join(ranges, ", ")
	}
	return f, true
}

// anchorGutterChar reports whether r is markdown container gutter: indentation
// or a blockquote marker.
//
// `>` is in the set because D361's own reasoning names blockquotes alongside
// list indentation — "markdown list and blockquote indentation is part of the
// LINE and not part of the QUOTE" — and a whitespace-only frame cannot see a
// blockquote at all, since `> ` begins at column 0. Nothing else joins the
// set: a list MARKER (`-`, `*`, `1.`) is deliberately excluded, because
// stripping it would let the frame consume prose rather than container.
func anchorGutterChar(r byte) bool { return r == ' ' || r == '\t' || r == '>' }

// anchorGutterFrame returns the longest leading run of gutter characters
// shared by EVERY non-blank line of the recorded range.
//
// Common, not per-line: a per-line dedent would strip indentation that differs
// between lines, which is a real difference between the quote and the file and
// must stay a fault. A blank line carries no gutter and would collapse every
// frame to "", so blank lines are not counted — they are also the lines a
// quote can never disagree about.
//
// THE BOUNDARY THIS DRAWS, stated because an unrecorded semantics limit is one
// nothing will notice being moved: a range that OPENS on the bullet line
// itself shares nothing (`- text` has gutter "", its continuations have "  "),
// so a quote spanning the marker line and its continuations is still refused
// even though the parent contains its words. That is the ruled semantics, not
// an oversight — widening it to a per-line dedent is what would let a quote
// assert a container the parent does not have. Pinned by
// TestVerifyAnchors_FrameIsCommonNotPerLine; reopening it is a ruling, not a
// patch.
func anchorGutterFrame(rangeText string) string {
	frame := ""
	first := true
	for _, line := range strings.Split(rangeText, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		n := 0
		for n < len(line) && anchorGutterChar(line[n]) {
			n++
		}
		run := line[:n]
		if first {
			frame, first = run, false
			continue
		}
		if len(run) < len(frame) {
			frame = frame[:len(run)]
		}
		for i := 0; i < len(frame); i++ {
			if frame[i] != run[i] {
				frame = frame[:i]
				break
			}
		}
		if frame == "" {
			return ""
		}
	}
	return frame
}

func truncateAnchor(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
