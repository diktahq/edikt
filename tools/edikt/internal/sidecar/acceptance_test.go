package sidecar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const acceptanceProposed = `---
type: adr
id: ADR-002
status: proposed
---

# ADR-002: PostgreSQL for orders

**Status:** proposed

## Status

Proposed

## Decision

Orders MUST be stored in PostgreSQL.
`

// acceptancePair writes an ADR as the extractor saw it, records its digest, and
// then replaces the ADR's text with what is on disk afterwards.
func acceptancePair(t *testing.T, extracted, live string) (sidecarPath, parentPath string) {
	t.Helper()
	dir := t.TempDir()
	parentPath = filepath.Join(dir, "ADR-002-postgresql.md")
	sidecarPath = filepath.Join(dir, "ADR-002-postgresql.edikt.yaml")
	digest := ""
	if extracted != "" {
		digest = "body_digest: " + BodyDigest(extracted) + "\n"
	}
	sidecarText := "# a comment that must survive\nschema_version: 2\ntopic: orders\npath: ADR-002-postgresql.md\n" + digest +
		"signals: [\"orders\"]\ndirectives:\n  - text: \"Orders MUST be stored in PostgreSQL. (ref: ADR-002)\"\n    source_excerpts:\n" +
		"      - {line_start: 17, line_end: 17, quote: \"Orders MUST be stored in PostgreSQL.\"}\n"
	for path, text := range map[string]string{parentPath: live, sidecarPath: sidecarText} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return sidecarPath, parentPath
}

func acceptedText(text string) string {
	return strings.NewReplacer("proposed", "accepted", "Proposed", "Accepted").Replace(text)
}

func TestRecordAcceptance(t *testing.T) {
	accepted := acceptedText(acceptanceProposed)
	cases := []struct {
		name      string
		extracted string
		live      string
		want      AcceptanceOutcome
	}{
		{"every status line flipped", acceptanceProposed, accepted, AcceptanceRecorded},
		{"one status line was already accepted", strings.Replace(acceptanceProposed, "\nProposed\n", "\nAccepted\n", 1), accepted, AcceptanceRecorded},
		{"different letter case", strings.Replace(acceptanceProposed, "**Status:** proposed", "**Status:** Proposed", 1), accepted, AcceptanceRecorded},
		{"text not changed since", accepted, accepted, AcceptanceCurrent},
		{"a rule changed with the status", acceptanceProposed, strings.Replace(accepted, "MUST be stored", "SHOULD be stored", 1), AcceptanceOtherChange},
		{"a sentence added with the status", acceptanceProposed, accepted + "\nBackups MUST run daily.\n", AcceptanceOtherChange},
		{"the word accepted elsewhere", acceptanceProposed + "\nThe risk is proposed.\n", accepted + "\nThe risk is accepted.\n", AcceptanceOtherChange},
		{"still proposed", acceptanceProposed, acceptanceProposed, AcceptanceNotAccepted},
		{"nothing recorded at extraction", "", accepted, AcceptanceNoBaseline},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sidecarPath, parentPath := acceptancePair(t, tc.extracted, tc.live)
			before, _ := os.ReadFile(sidecarPath)
			got, err := RecordAcceptance(sidecarPath, parentPath)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("outcome %v, want %v", got, tc.want)
			}
			after, _ := os.ReadFile(sidecarPath)
			if tc.want != AcceptanceRecorded {
				if string(after) != string(before) {
					t.Fatalf("the sidecar changed:\n%s", after)
				}
				return
			}
			want := strings.Replace(string(before), BodyDigest(tc.extracted), BodyDigest(tc.live), 1)
			if string(after) != want {
				t.Fatalf("more than the digest changed:\n%s", after)
			}
			parent, _ := os.ReadFile(parentPath)
			if string(parent) != tc.live {
				t.Fatal("the ADR itself was changed")
			}
		})
	}
}

// A later edit must still be reported: recording the acceptance moves the
// baseline, it does not switch the signal off.
func TestRecordAcceptanceKeepsLaterDrift(t *testing.T) {
	accepted := acceptedText(acceptanceProposed)
	sidecarPath, parentPath := acceptancePair(t, acceptanceProposed, accepted)
	if _, err := RecordAcceptance(sidecarPath, parentPath); err != nil {
		t.Fatal(err)
	}
	sc, err := Load(sidecarPath)
	if err != nil {
		t.Fatal(err)
	}
	if r := CheckBodyDrift("ADR-002", sc.BodyDigest, accepted); r.Verdict != BodyUnchanged {
		t.Fatalf("after recording: %s", r.Status)
	}
	if r := CheckBodyDrift("ADR-002", sc.BodyDigest, accepted+"\nBackups MUST run daily.\n"); r.Verdict != BodyDrifted {
		t.Fatalf("an added rule after recording: %s", r.Status)
	}
}
