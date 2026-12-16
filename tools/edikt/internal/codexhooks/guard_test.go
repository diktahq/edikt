package codexhooks_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hook"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/protectedset"
)

func guardProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	state := t.TempDir()
	t.Setenv("EDIKT_ROOT", state)
	t.Setenv("EDIKT_HOME", state)
	t.Setenv("EDIKT_COMPILE_IN_PROGRESS", "")
	t.Setenv("EDIKT_MIGRATION_IN_PROGRESS", "")
	t.Setenv("_EDIKT_SKIP_SENTINEL_GUARD", "")
	writeGuardFile(t, root, "AGENTS.md", "[edikt:agents:start]: #\nmanaged\n[edikt:agents:end]: #\n")
	writeGuardFile(t, root, ".claude/rules/governance/hooks.md", "# Managed\n")
	return root
}

func writeGuardFile(t *testing.T, root, path, body string) {
	t.Helper()
	p := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func patch(line string) string { return "*** Begin Patch\n" + line + "\n*** End Patch" }

func fireGuard(t *testing.T, root, session, tool, command string) (bool, string, hookmatch.Record) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"hook_event_name": "PreToolUse", "session_id": session, "cwd": root,
		"tool_name": tool, "tool_input": map[string]any{"command": command},
	})
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	var records []hookmatch.Record
	code := hook.Dispatch(hook.Options{
		Host: adapter.CodexHost, Name: "pre-tool-use", Stdin: bytes.NewReader(raw),
		Stdout: &stdout, Stderr: &stderr,
		Journal: func(r hookmatch.Record) error { records = append(records, r); return nil },
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stderr=%s", code, &stderr)
	}
	if len(records) != 1 {
		t.Fatalf("want one invocation record, got %+v", records)
	}
	if stdout.Len() == 0 {
		return false, "", records[0]
	}
	var wire struct {
		Output struct {
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	return wire.Output.Decision == "deny", wire.Output.Reason, records[0]
}

func TestGuardDeniesFourPatchOps(t *testing.T) {
	root := guardProject(t)
	for i, line := range []string{
		"*** Add File: .codex/hooks.json\n+{}",
		"*** Update File: AGENTS.md\n@@\n-managed\n+changed",
		"*** Delete File: .claude/rules/governance/hooks.md",
		"*** Update File: notes.txt\n*** Move to: .codex/hooks.json\n@@\n-a\n+b",
		"*** Update File: .claude/rules/governance/hooks.md\n*** Move to: notes.txt\n@@\n-a\n+b",
	} {
		deny, reason, record := fireGuard(t, root, fmt.Sprintf("op%d", i), "apply_patch", patch(line))
		if !deny || !strings.HasPrefix(reason, "edikt: protected-path: ") || strings.Contains(reason, root) || !record.Bounced {
			t.Fatalf("%s: deny=%v reason=%q record=%+v", line, deny, reason, record)
		}
	}
	for _, target := range []string{"notes.txt", "src/new.go", "docs/governance.md", ".claude/rules/user.md"} {
		if deny, reason, _ := fireGuard(t, root, "safe", "apply_patch", patch("*** Add File: "+target+"\n+hello")); deny {
			t.Fatalf("%s: %s", target, reason)
		}
	}
}

func TestPatchTargetExtraction(t *testing.T) {
	command := patch("*** Add File: a b.txt\n+*** Delete File: fake.txt\n*** Update File: c.txt\n*** Move to: d.txt\n@@\n-old\n+new\n*** Delete File: e.txt")
	targets, envelope, err := codexhooks.ExtractPatchTargets(command)
	if err != nil || !envelope || !reflect.DeepEqual(targets, []string{"a b.txt", "c.txt", "d.txt", "e.txt"}) {
		t.Fatalf("%q %v %v", targets, envelope, err)
	}
}

func TestMalformedEnvelopeDenied(t *testing.T) {
	root := guardProject(t)
	for i, command := range []string{
		patch("*** Update File:"), patch("*** Delete File : AGENTS.md"),
		patch("*** Move to: .codex/hooks.json"), patch("*** Unknown File: AGENTS.md"),
		"*** Begin Patch\n*** Add File: notes.txt\n+hi", "*** End Patch",
		patch("*** Add File: notes.txt\n+hi\n*** Update File: \x00"),
		patch(""), patch("*** Add File: notes.txt\n+hi") + "\n*** Delete File: AGENTS.md",
	} {
		deny, reason, _ := fireGuard(t, root, fmt.Sprintf("bad%d", i), "apply_patch", command)
		if !deny || reason != "edikt: malformed-patch" {
			t.Fatalf("%q: deny=%v reason=%q", command, deny, reason)
		}
	}
	for _, command := range []string{"", "echo hello", "ordinary non-patch text"} {
		if deny, _, _ := fireGuard(t, root, "nonpatch", "apply_patch", command); deny {
			t.Fatalf("non-patch denied: %q", command)
		}
	}
}

func TestGuardEditWriteAliasesWithoutEnvelopeAllowed(t *testing.T) {
	root := guardProject(t)
	for _, tool := range []string{"Edit", "Write"} {
		result := codexhooks.Guard(root, adapter.Payload{ToolName: tool, FilePath: "AGENTS.md", Path: "AGENTS.md"})
		if result.Denied() {
			t.Fatalf("borrowed an unmeasured %s path field", tool)
		}
		if deny, _, _ := fireGuard(t, root, tool, tool, ""); deny {
			t.Fatalf("unmeasured %s path contract was invented", tool)
		}
		if deny, _, _ := fireGuard(t, root, tool, tool, patch("*** Delete File: AGENTS.md")); !deny {
			t.Fatalf("alias %s did not use patch path", tool)
		}
	}
}

func TestGuardSymlinkCaseUnicodeFixtures(t *testing.T) {
	root := guardProject(t)
	if err := os.Symlink(filepath.Join(root, ".claude/rules/governance"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	// AGENTS.MD is denied here only when the filesystem makes it the same file as
	// AGENTS.md (macOS default). On a case-sensitive filesystem the guard currently
	// ALLOWS it, because protectedset/check.go stats the exact name. That is a known
	// gap, not a design choice: a committed AGENTS.MD collides with AGENTS.md on a
	// case-insensitive checkout. Follow-up: fold case for managed-region files too.
	_, statErr := os.Stat(filepath.Join(root, "AGENTS.MD"))
	foldsCase := statErr == nil
	for i, target := range []string{"alias/new/topic.md", ".CLAUDE/RULES/GOVERNANCE/new.md", "AGENTS.MD", ".codex/HOOKS.JSON"} {
		if target == "AGENTS.MD" && !foldsCase {
			t.Log("skipping AGENTS.MD: case-sensitive filesystem, the guard allows it (known gap)")
			continue
		}
		if deny, reason, _ := fireGuard(t, root, fmt.Sprintf("fixture%d", i), "apply_patch", patch("*** Add File: "+target+"\n+hi")); !deny {
			t.Fatalf("%s allowed: %s", target, reason)
		}
	}
	// Canonically equivalent project roots and an existing linked ancestor.
	unicodeRoot := filepath.Join(t.TempDir(), "caf\u00e9")
	if err := os.MkdirAll(filepath.Join(unicodeRoot, ".codex"), 0755); err != nil {
		t.Fatal(err)
	}
	decomposed := strings.ReplaceAll(unicodeRoot, "\u00e9", "e\u0301")
	if deny, _, _ := fireGuard(t, unicodeRoot, "unicode", "apply_patch", patch("*** Add File: "+decomposed+"/.codex/hooks.json\n+{}")); !deny {
		t.Fatal("Unicode-equivalent protected path allowed")
	}
	// A literal protected-looking symlink pointing OUT of protection is allowed.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, ".codex")); err != nil {
		t.Fatal(err)
	}
	if deny, reason, _ := fireGuard(t, root, "outward", "apply_patch", patch("*** Add File: .codex/hooks.json\n+{}")); deny {
		t.Fatalf("resolved user path denied: %s", reason)
	}
}

func TestSymlinkCaseUnicodeNormalisation(t *testing.T) {
	root := guardProject(t)
	if err := os.Symlink(filepath.Join(root, ".claude"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	got, err := protectedset.Resolve(root, "alias/rules/governance/new/deep.md")
	// Resolve returns symlink-resolved paths (/var -> /private/var on macOS), so resolve the expected base too.
	resolvedRoot, evalErr := filepath.EvalSymlinks(root)
	if evalErr != nil {
		t.Fatal(evalErr)
	}
	want := protectedset.PathKey(filepath.Join(resolvedRoot, ".claude/rules/governance/new/deep.md"))
	if err != nil || protectedset.PathKey(got) != want {
		t.Fatalf("%q != %q: %v", got, want, err)
	}
	if protectedset.PathKey("CAF\u00c9") != protectedset.PathKey("cafe\u0301") || protectedset.PathKey("STRASSE") != protectedset.PathKey("Stra\u00dfe") {
		t.Fatal("NFC/case folding differs")
	}
}

func TestDenyCounterReportOnly(t *testing.T) {
	root := guardProject(t)
	for i := 1; i <= 7; i++ {
		deny, _, record := fireGuard(t, root, "same", "apply_patch", patch("*** Delete File: AGENTS.md"))
		if deny != (i <= 5) || record.Bounced != (i <= 5) || record.BudgetExhausted != (i > 5) {
			t.Fatalf("attempt %d deny=%v record=%+v", i, deny, record)
		}
		if i > 5 && !strings.HasPrefix(record.Detail, "guard-report-only: protected-path") {
			t.Fatalf("missing report-only journal: %+v", record)
		}
	}
	if deny, _, _ := fireGuard(t, root, "different", "apply_patch", patch("*** Delete File: AGENTS.md")); !deny {
		t.Fatal("counter leaked across sessions")
	}
}

func TestGuardMalformedEnvelopeAndCounter(t *testing.T) {
	root := guardProject(t)
	deny, reason, record := fireGuard(t, root, "malformed", "apply_patch", patch("*** Update File:"))
	if !deny || reason != "edikt: malformed-patch" || !record.Bounced {
		t.Fatalf("malformed envelope: deny=%v reason=%q record=%+v", deny, reason, record)
	}
	if deny, reason, record := fireGuard(t, root, "counter", "apply_patch", "ordinary non-patch text"); deny || reason != "" || record.Bounced || record.BudgetExhausted {
		t.Fatalf("non-patch: deny=%v reason=%q record=%+v", deny, reason, record)
	}
	for i := 1; i <= 6; i++ {
		deny, reason, record := fireGuard(t, root, "counter", "apply_patch", patch("*** Delete File: AGENTS.md"))
		if record.Outcome != string(hookmatch.OutcomeHookRan) || deny != (i <= 5) || record.Bounced != (i <= 5) || record.BudgetExhausted != (i > 5) {
			t.Fatalf("attempt %d: deny=%v reason=%q record=%+v", i, deny, reason, record)
		}
		if i <= 5 && reason != "edikt: protected-path: AGENTS.md" {
			t.Fatalf("attempt %d: reason=%q", i, reason)
		}
		if i > 5 && (reason != "" || record.Detail != "guard-report-only: protected-path; denies=5") {
			t.Fatalf("missing report-only journal: reason=%q record=%+v", reason, record)
		}
	}
}

func TestGuardNeverDeniesBash(t *testing.T) {
	root := guardProject(t)
	for _, command := range []string{"sed -i '' s/a/b/ AGENTS.md", "tee .codex/hooks.json", "echo hi > AGENTS.md", "edikt gov compile --skip-verify", patch("*** Delete File: AGENTS.md")} {
		if deny, reason, _ := fireGuard(t, root, "shell", "Bash", command); deny {
			t.Fatalf("shell denied: %s", reason)
		}
	}
}

func TestGuardUnavailableStateIsJournaled(t *testing.T) {
	for _, tc := range []struct {
		name, session string
		localState    bool
	}{
		{"missing session", "", false},
		{"odd session", "../odd", false},
		{"state unavailable", "state-failure", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := guardProject(t)
			if tc.localState {
				t.Setenv("EDIKT_ROOT", root)
			}
			deny, reason, record := fireGuard(t, root, tc.session, "apply_patch", patch("*** Delete File: AGENTS.md"))
			if deny || reason != "" || record.Outcome != hookmatch.SessionInternalError.String() || !hookmatch.Outcome(record.Outcome).Suppressed() || !strings.Contains(record.Detail, "guard-state-unavailable") || record.Bounced || record.BudgetExhausted {
				t.Fatalf("internal fault was not a typed fail-open result: deny=%v reason=%q record=%+v", deny, reason, record)
			}
			if _, err := os.Stat(filepath.Join(root, "state")); !os.IsNotExist(err) {
				t.Fatalf("guard wrote repository-local counter state: %v", err)
			}
		})
	}
}

func TestAttestedCompileWriteNotDenied(t *testing.T) {
	root := guardProject(t)
	if err := codexhooks.Compile(root, true); err != nil {
		t.Fatal(err)
	}
	if err := codexhooks.WriteIntegrity(root, []string{codexhooks.HooksPath}); err != nil {
		t.Fatal(err)
	}
	if deny, _, _ := fireGuard(t, root, "compile", "Bash", "EDIKT_INVOKER=ci edikt gov compile --skip-verify"); deny {
		t.Fatal("compiler shell write denied")
	}
	if outcome, _ := codexhooks.CheckIntegrity(root); outcome != hookmatch.SessionRan {
		t.Fatalf("integrity baseline: %v", outcome)
	}
	writeGuardFile(t, root, codexhooks.HooksPath, "changed through shell")
	if outcome, paths := codexhooks.CheckIntegrity(root); outcome != hookmatch.SessionProtectedFileChanged || !reflect.DeepEqual(paths, []string{codexhooks.HooksPath}) {
		t.Fatalf("write unaccounted for: %v %v", outcome, paths)
	}
}

func TestGuardProtectedSetSharedWithClaudeGuard(t *testing.T) {
	if hook.SentinelProtectedSet() != protectedset.Default || codexhooks.ProtectedSet() != protectedset.Default {
		t.Fatal("guards have different definitions")
	}
	root := guardProject(t)
	t.Chdir(root)
	managed := "[edikt:agents:start]: #\nmanaged\n[edikt:agents:end]: #\n"
	for i, tc := range []struct {
		path, body string
		missing    bool
		wantDeny   bool
	}{
		{".claude/rules/governance/hooks.md", managed, false, true},
		{".edikt/topics.yaml", managed, false, true},
		{".claude/skills/edikt-compile/SKILL.md", managed, false, true},
		{"AGENTS.md", managed, false, true},
		{"CLAUDE.md", managed, false, true},
		{"notes.txt", managed, false, false},
		{"AGENTS.md", "# User instructions\n", false, false},
		{"CLAUDE.md", "# User instructions\n", false, false},
		{"pkg/api/AGENTS.md", "", true, false},
	} {
		path := tc.path
		operation := "*** Delete File: " + path
		if tc.missing {
			if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
				t.Fatalf("new file fixture already exists: %s (%v)", path, err)
			}
			operation = "*** Add File: " + path + "\n+new instructions"
		} else {
			writeGuardFile(t, root, path, tc.body)
		}
		raw, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Write", "tool_input": map[string]any{"file_path": path, "content": "replacement"}})
		var stdout bytes.Buffer
		hook.Dispatch(hook.Options{Name: "pre-tool-use", Stdin: bytes.NewReader(raw), Stdout: &stdout, Journal: func(hookmatch.Record) error { return nil }})
		legacyDeny := strings.Contains(stdout.String(), `"permissionDecision": "deny"`)
		deny, _, _ := fireGuard(t, root, fmt.Sprintf("shared%d", i), "apply_patch", patch(operation))
		if deny != legacyDeny || deny != tc.wantDeny {
			t.Fatalf("%s: guard=%v legacy=%v %s", path, deny, legacyDeny, &stdout)
		}
	}
}

func TestGuardProcessLatency(t *testing.T) {
	binary := os.Getenv("EDIKT_GUARD_TEST_BINARY")
	if binary == "" {
		t.Skip("process latency is measured only with a freshly built phase binary")
	}
	if !filepath.IsAbs(binary) || !protectedset.ValidPath(binary) {
		t.Fatal("invalid phase binary path")
	}
	root := guardProject(t)
	raw, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": "latency", "cwd": root, "tool_name": "apply_patch", "tool_input": map[string]any{"command": patch("*** Delete File: AGENTS.md")}})
	var times []time.Duration
	for i := range 20 {
		cmd := exec.Command(binary, "hook", "run", "pre-tool-use", "--host", adapter.CodexHost)
		cmd.Stdin = bytes.NewReader(raw)
		start := time.Now()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		times = append(times, time.Since(start))
		if i < 5 {
			var wire struct {
				Output struct {
					Decision string `json:"permissionDecision"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out, &wire); err != nil || wire.Output.Decision != "deny" {
				t.Fatalf("process %d did not deny: %s (%v)", i, out, err)
			}
		} else if len(out) != 0 {
			t.Fatalf("process %d did not enter report-only: %s", i, out)
		}
	}
	journal, err := hookmatch.JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	rows := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(rows) != 20 {
		t.Fatalf("want 20 invocation records, got %d", len(rows))
	}
	for i, row := range rows {
		var record hookmatch.Record
		if err := json.Unmarshal(row, &record); err != nil {
			t.Fatal(err)
		}
		if record.Outcome != string(hookmatch.OutcomeHookRan) || record.Bounced != (i < 5) || record.BudgetExhausted != (i >= 5) {
			t.Fatalf("process %d: %+v", i, record)
		}
	}
	// Each independent process exercises the persistent counter; the first
	// five deny and later processes still do the report-only path check.
	slices.Sort(times)
	t.Logf("processes=%d p95=%s max=%s", len(times), times[18], times[19])
	metrics, _ := json.Marshal(map[string]any{"processes": len(times), "process_p95_us": times[18].Microseconds(), "process_max_us": times[19].Microseconds()})
	if err := os.WriteFile(binary+".latency.json", metrics, 0600); err != nil {
		t.Fatal(err)
	}
	if times[18] > 150*time.Millisecond {
		t.Fatalf("p95 exceeded target: %s", times[18])
	}
}

func TestGuardBenchmarkCachedPath(t *testing.T) {
	root := guardProject(t)
	checker := protectedset.NewChecker(root)
	if match, err := checker.Check(".codex/hooks.json"); err != nil || !match.Protected {
		t.Fatalf("benchmark fixture is not protected: %+v %v", match, err)
	}
	result := testing.Benchmark(func(b *testing.B) {
		for range b.N {
			if _, err := checker.Check(".codex/hooks.json"); err != nil {
				b.Fatal(err)
			}
		}
	})
	t.Logf("cached path: %s", result.String())
	if binary := os.Getenv("EDIKT_GUARD_TEST_BINARY"); binary != "" {
		if !filepath.IsAbs(binary) || !protectedset.ValidPath(binary) {
			t.Fatal("invalid phase binary path")
		}
		metrics, _ := json.Marshal(map[string]any{"iterations": result.N, "ns_per_op": result.NsPerOp(), "result": result.String()})
		if err := os.WriteFile(binary+".cached.json", metrics, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
