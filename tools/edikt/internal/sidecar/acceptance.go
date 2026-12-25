package sidecar

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/parse"
)

// AcceptanceOutcome is what RecordAcceptance found.
type AcceptanceOutcome int

const (
	// AcceptanceRecorded — only the status had changed; the accepted text is
	// the new baseline.
	AcceptanceRecorded AcceptanceOutcome = iota
	// AcceptanceCurrent — the baseline already matches the text on disk.
	AcceptanceCurrent
	// AcceptanceNoBaseline — the sidecar records no digest to compare with.
	AcceptanceNoBaseline
	// AcceptanceNotAccepted — the ADR's status is not accepted.
	AcceptanceNotAccepted
	// AcceptanceOtherChange — something besides the status changed.
	AcceptanceOtherChange
)

// The places an ADR states its status: the frontmatter, a `**Status:**` line,
// and the line under a `## Status` heading.
var (
	frontmatterAcceptedRe = regexp.MustCompile(`(?i)^(status:\s*["']?)(accepted)(["']?\s*)$`)
	boldAcceptedRe        = regexp.MustCompile(`(?i)^(\s*\*\*Status:\*\*\s*)(accepted)(\s*)$`)
	plainAcceptedRe       = regexp.MustCompile(`(?i)^(\s*)(accepted)(\s*)$`)
	statusHeadingRe       = regexp.MustCompile(`(?i)^#{1,6}\s+status\s*$`)
)

// RecordAcceptance moves the body-drift baseline over an acceptance.
//
// /edikt:adr:new extracts the rules while an ADR is still proposed, and accepts
// it only once that extraction verifies. So the digest is always taken before
// the last edit, and every new ADR would be reported as changed since
// extraction, with a paid re-extraction as the remedy.
//
// The digest is taken over every word on purpose, so this neither
// ignores the status nor trusts the caller. It undoes the acceptance and
// compares: when the text with `proposed` in place of `accepted` has exactly the
// recorded digest, the extraction read every other word that is there now. Any
// other difference leaves the sidecar as it is.
func RecordAcceptance(sidecarPath, parentPath string) (AcceptanceOutcome, error) {
	parent, err := os.ReadFile(parentPath)
	if err != nil {
		return AcceptanceNotAccepted, err
	}
	sc, err := Load(sidecarPath)
	if err != nil {
		return AcceptanceNotAccepted, err
	}
	doc, err := parse.LoadDocumentBytes(parentPath, parent)
	if err != nil {
		return AcceptanceNotAccepted, err
	}
	live := BodyDigest(string(parent))
	switch {
	case !doc.IsIncluded(KindADR):
		return AcceptanceNotAccepted, nil
	case strings.TrimSpace(sc.BodyDigest) == "":
		return AcceptanceNoBaseline, nil
	case sc.BodyDigest == live:
		return AcceptanceCurrent, nil
	case !wasProposed(doc.Body, sc.BodyDigest):
		return AcceptanceOtherChange, nil
	}
	if err := InsertKeyInPlace(sidecarPath, []KeyValue{{Key: "body_digest", Value: live}}); err != nil {
		return AcceptanceOtherChange, fmt.Errorf("record the accepted text: %w", err)
	}
	return AcceptanceRecorded, nil
}

// wasProposed reports whether body had the given digest before its status
// became accepted. Each place may have said `proposed`, `Proposed`, or already
// `accepted`, which is at most 27 texts to compare.
func wasProposed(body, digest string) bool {
	lines := strings.Split(body, "\n")
	places := statusLines(lines)
	var try func(i int) bool
	try = func(i int) bool {
		if i == len(places) {
			return BodyDigest(strings.Join(lines, "\n")) == digest
		}
		p := places[i]
		accepted := lines[p.line]
		defer func() { lines[p.line] = accepted }()
		for _, word := range []string{"proposed", "Proposed", "${2}"} {
			lines[p.line] = p.re.ReplaceAllString(accepted, "${1}"+word+"${3}")
			if try(i + 1) {
				return true
			}
		}
		return false
	}
	return try(0)
}

type statusLine struct {
	line int
	re   *regexp.Regexp
}

// statusLines finds the first line of each kind that says `accepted`.
func statusLines(lines []string) []statusLine {
	var found []statusLine
	start := 0
	if len(lines) > 0 && lines[0] == "---" {
		for i := 1; i < len(lines); i++ {
			if lines[i] == "---" {
				start = i + 1
				break
			}
		}
		for i := 1; i < start; i++ {
			if frontmatterAcceptedRe.MatchString(lines[i]) {
				found = append(found, statusLine{i, frontmatterAcceptedRe})
				break
			}
		}
	}
	for i := start; i < len(lines); i++ {
		if boldAcceptedRe.MatchString(lines[i]) {
			found = append(found, statusLine{i, boldAcceptedRe})
			break
		}
	}
	for i := start; i < len(lines); i++ {
		if !statusHeadingRe.MatchString(lines[i]) {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "" {
				continue
			}
			if plainAcceptedRe.MatchString(lines[j]) {
				found = append(found, statusLine{j, plainAcceptedRe})
			}
			break
		}
		break
	}
	return found
}
