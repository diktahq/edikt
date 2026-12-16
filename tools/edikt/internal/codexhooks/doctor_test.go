package codexhooks_test

import (
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
)

func TestDoctorStateTable(t *testing.T) {
	good := codexhooks.DoctorChecks{Enabled: true, RegistrationOK: true, VersionMatches: true, TrustPresent: true, CodexVersion: "0.166.0", Journal: codexhooks.JournalEvidence{Found: true, Count: 2, SessionStart: true, PreToolUse: true}}
	for _, tc := range []struct {
		name   string
		change func(*codexhooks.DoctorChecks)
		state  codexhooks.DoctorState
		reason codexhooks.DoctorReason
	}{
		{"enforced", func(*codexhooks.DoctorChecks) {}, codexhooks.DoctorEnforced, codexhooks.DoctorOK},
		{"off", func(c *codexhooks.DoctorChecks) { *c = codexhooks.DoctorChecks{} }, codexhooks.DoctorOff, codexhooks.DoctorOK},
		{"no journal", func(c *codexhooks.DoctorChecks) { c.Journal = codexhooks.JournalEvidence{} }, codexhooks.DoctorUnverified, codexhooks.DoctorOK},
		{"unobserved journal", func(c *codexhooks.DoctorChecks) { c.Journal.Found = false }, codexhooks.DoctorUnverified, codexhooks.DoctorOK},
		{"zero records", func(c *codexhooks.DoctorChecks) { c.Journal.Count = 0 }, codexhooks.DoctorUnverified, codexhooks.DoctorOK},
		{"session only", func(c *codexhooks.DoctorChecks) { c.Journal.PreToolUse = false }, codexhooks.DoctorUnverified, codexhooks.DoctorOK},
		{"guard only", func(c *codexhooks.DoctorChecks) { c.Journal.SessionStart = false }, codexhooks.DoctorUnverified, codexhooks.DoctorOK},
		{"stale", func(c *codexhooks.DoctorChecks) { c.RegistrationOK = false }, codexhooks.DoctorDegraded, codexhooks.DoctorHooksStale},
		{"changed", func(c *codexhooks.DoctorChecks) {
			c.Integrity = hookmatch.SessionProtectedFileChanged
			c.ChangedPaths = []string{".codex/hooks.json"}
		}, codexhooks.DoctorDegraded, codexhooks.DoctorProtectedChanged},
		{"missing integrity", func(c *codexhooks.DoctorChecks) { c.Integrity = hookmatch.SessionIntegrityRecordMissing }, codexhooks.DoctorDegraded, codexhooks.DoctorIntegrityMissing},
		{"unsafe binary", func(c *codexhooks.DoctorChecks) { c.BinaryReason = codexhooks.DoctorBinaryUnsafe }, codexhooks.DoctorDegraded, codexhooks.DoctorBinaryUnsafe},
		{"receipt", func(c *codexhooks.DoctorChecks) { c.BinaryReason = codexhooks.DoctorReceiptMismatch }, codexhooks.DoctorDegraded, codexhooks.DoctorReceiptMismatch},
		{"version", func(c *codexhooks.DoctorChecks) { c.VersionMatches = false }, codexhooks.DoctorDegraded, codexhooks.DoctorVersionMismatch},
		{"trust", func(c *codexhooks.DoctorChecks) { c.TrustPresent = false }, codexhooks.DoctorDegraded, codexhooks.DoctorTrustMissing},
		{"host version unknown", func(c *codexhooks.DoctorChecks) { c.CodexVersion = "" }, codexhooks.DoctorDegraded, codexhooks.DoctorCodexUnknown},
		{"host version outside", func(c *codexhooks.DoctorChecks) { c.CodexVersion = "0.167.0" }, codexhooks.DoctorDegraded, codexhooks.DoctorCodexOutsideRange},
		{"broken journal", func(c *codexhooks.DoctorChecks) { c.Journal.Failure = codexhooks.DoctorJournalInvalid }, codexhooks.DoctorDegraded, codexhooks.DoctorJournalInvalid},
		{"guard report only", func(c *codexhooks.DoctorChecks) { c.Journal.Failure = codexhooks.DoctorGuardReportOnly }, codexhooks.DoctorDegraded, codexhooks.DoctorGuardReportOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks := good
			tc.change(&checks)
			got := codexhooks.EvaluateDoctor(checks)
			if got.State != tc.state || got.Reason != tc.reason {
				t.Fatalf("got %+v, want %s (%s)", got, tc.state, tc.reason)
			}
		})
	}
}

func TestNoBashDenyAndDoctorLabel(t *testing.T) {
	root := isolated(t)
	for _, command := range []string{"echo changed > .codex/hooks.json", "tee AGENTS.md", "python3 -c 'open(\"AGENTS.md\",\"w\").write(\"changed\")'"} {
		guard := codexhooks.Guard(root, adapter.Payload{ToolName: "Bash", Command: command})
		if guard.Denied() || !guard.Response().IsZero() {
			t.Fatalf("shell denied: %+v", guard)
		}
	}
	if codexhooks.ShellCoverageLabel != "shell coverage: detection only (ADR-078)" {
		t.Fatal(codexhooks.ShellCoverageLabel)
	}
}
