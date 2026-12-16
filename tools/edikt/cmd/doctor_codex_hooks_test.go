package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hook"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
)

func doctorHooksFixture(t *testing.T) (string, string) {
	t.Helper()
	base := resolvedTempDir(t)
	for key, sub := range map[string]string{"HOME": "home", "EDIKT_HOME": "edikt", "EDIKT_ROOT": "edikt", "CODEX_HOME": "codex", "XDG_CONFIG_HOME": "xdg"} {
		dir := filepath.Join(base, sub)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, dir)
	}
	root := filepath.Join(base, "repo")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(base, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "platforms: [claude, codex]\nedikt_version: v1.2.3\ncodex:\n  hooks:\n    enabled: true\n")
	if err := codexhooks.Compile(root, true); err != nil {
		t.Fatal(err)
	}
	if err := codexhooks.WriteIntegrity(root, []string{codexhooks.HooksPath, codexhooks.MarkerPath}); err != nil {
		t.Fatal(err)
	}
	trust := fmt.Sprintf("[projects.%q]\ntrust_level = \"trusted\"\n[hooks.state.%q]\ntrusted_hash = \"sha256:%s\"\n[hooks.state.%q]\ntrusted_hash = \"sha256:%s\"\n", root, filepath.Join(root, codexhooks.HooksPath)+":session_start:0:0", strings.Repeat("a", 64), filepath.Join(root, codexhooks.HooksPath)+":pre_tool_use:0:0", strings.Repeat("b", 64))
	writeFile(t, filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"), trust)
	return root, os.Getenv("EDIKT_ROOT")
}

func fireDoctorHooks(t *testing.T, root, version string) {
	t.Helper()
	for _, item := range []struct{ name, event string }{{"session-start", "SessionStart"}, {"pre-tool-use", "PreToolUse"}} {
		raw, err := json.Marshal(map[string]any{"hook_event_name": item.event, "session_id": "doctor-session", "cwd": root, "tool_name": "apply_patch", "tool_input": map[string]string{"command": "ordinary text"}})
		if err != nil {
			t.Fatal(err)
		}
		if rc := hook.Dispatch(hook.Options{Host: adapter.CodexHost, Name: item.name, Version: version, Stdin: bytes.NewReader(raw)}); rc != 0 {
			t.Fatalf("dispatch: %d", rc)
		}
	}
}

func TestDoctorStates(t *testing.T) {
	root, edikt := doctorHooksFixture(t)
	var out bytes.Buffer
	runCodexHooksCheck(root, edikt, &out)
	if !strings.Contains(out.String(), "Codex hooks: DEGRADED") || !strings.Contains(out.String(), "Codex version: unknown") || !strings.Contains(out.String(), codexhooks.ShellCoverageLabel) || !strings.Contains(out.String(), "journal: absent") {
		t.Fatal(out.String())
	}
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: false\n")
	out.Reset()
	// OFF has no hook checkout subject, even with no Git executable.
	if n := runCodexHooksCheck(root, edikt, &out); n != 0 || !strings.HasPrefix(strings.TrimSpace(out.String()), "Codex hooks: OFF\n") || strings.Contains(out.String(), "Codex checkout:") || len(strings.Split(strings.TrimSpace(out.String()), "\n")) != 2 || !strings.Contains(out.String(), "Codex review route: launcher") {
		t.Fatalf("warnings=%d output=%s", n, &out)
	}
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "platforms: [claude]\n")
	out.Reset()
	if n := runCodexHooksCheck(root, edikt, &out); n != 0 || out.Len() != 0 {
		t.Fatalf("host-only project changed: %d %s", n, &out)
	}
}

// These observations are unit inputs, not a claim that an installed host was
// measured. The journal evidence comes from the real dispatcher and writer.
func TestDoctorStateTable(t *testing.T) {
	root, _ := doctorHooksFixture(t)
	metadata, err := codexhooks.InvocationMetadata(root, "1.2.3", "SessionStart")
	if err != nil {
		t.Fatal(err)
	}
	evidence := readCodexHookEvidence(root, metadata.HooksFileHash, "1.2.3")
	good := codexhooks.DoctorChecks{Enabled: true, RegistrationOK: true, TrustPresent: true, VersionMatches: true, CodexVersion: "0.166.0", Journal: evidence}
	if got := codexhooks.EvaluateDoctor(good); got.State != codexhooks.DoctorUnverified {
		t.Fatalf("absent evidence: %+v", got)
	}
	fireDoctorHooks(t, root, "1.2.3")
	good.Journal = readCodexHookEvidence(root, metadata.HooksFileHash, "1.2.3")
	if good.Journal.Count != 2 {
		t.Fatalf("journal evidence: %+v", good.Journal)
	}
	if got := codexhooks.EvaluateDoctor(good); got.State != codexhooks.DoctorEnforced {
		t.Fatalf("complete unit observations: %+v", got)
	}
	for _, tc := range []struct {
		name   string
		change func(*codexhooks.DoctorChecks)
		state  codexhooks.DoctorState
		reason codexhooks.DoctorReason
	}{
		{"OFF", func(c *codexhooks.DoctorChecks) { c.Enabled = false }, codexhooks.DoctorOff, codexhooks.DoctorOK},
		{"UNVERIFIED", func(c *codexhooks.DoctorChecks) { c.Journal.PreToolUse = false }, codexhooks.DoctorUnverified, codexhooks.DoctorOK},
		{"ENFORCED", func(*codexhooks.DoctorChecks) {}, codexhooks.DoctorEnforced, codexhooks.DoctorOK},
		{"repo binary", func(c *codexhooks.DoctorChecks) { c.BinaryReason = codexhooks.DoctorBinaryUnsafe }, codexhooks.DoctorDegraded, codexhooks.DoctorBinaryUnsafe},
		{"receipt mismatch", func(c *codexhooks.DoctorChecks) { c.BinaryReason = codexhooks.DoctorReceiptMismatch }, codexhooks.DoctorDegraded, codexhooks.DoctorReceiptMismatch},
		{"outside verified range", func(c *codexhooks.DoctorChecks) { c.CodexVersion = "0.167.0" }, codexhooks.DoctorDegraded, codexhooks.DoctorCodexOutsideRange},
		{"unknown version", func(c *codexhooks.DoctorChecks) { c.CodexVersion = "" }, codexhooks.DoctorDegraded, codexhooks.DoctorCodexUnknown},
		{"pin mismatch", func(c *codexhooks.DoctorChecks) { c.VersionMatches = false }, codexhooks.DoctorDegraded, codexhooks.DoctorVersionMismatch},
		{"trust absent", func(c *codexhooks.DoctorChecks) { c.TrustPresent = false }, codexhooks.DoctorDegraded, codexhooks.DoctorTrustMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks := good
			tc.change(&checks)
			if got := codexhooks.EvaluateDoctor(checks); got.State != tc.state || got.Reason != tc.reason {
				t.Fatalf("got %+v; want %s (%s)", got, tc.state, tc.reason)
			}
		})
	}
	for _, version := range []string{"1.2.4", ""} {
		good.Journal = readCodexHookEvidence(root, metadata.HooksFileHash, version)
		if got := codexhooks.EvaluateDoctor(good); got.State != codexhooks.DoctorUnverified {
			t.Fatalf("wrong version: %+v", got)
		}
	}
	good.Journal = readCodexHookEvidence(root, strings.Repeat("f", 64), "1.2.3")
	if got := codexhooks.EvaluateDoctor(good); got.State != codexhooks.DoctorUnverified {
		t.Fatalf("wrong hash: %+v", got)
	}
	other := resolvedTempDir(t)
	if e := readCodexHookEvidence(other, metadata.HooksFileHash, "1.2.3"); e.SessionStart || e.PreToolUse {
		t.Fatalf("other project evidence: %+v", e)
	}
}

func TestDoctorMeasuredVersionCommand(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	// The path check correctly refuses any writable ancestor, including /tmp.
	// Put this installed-binary fixture in the checkout, outside the test project.
	dir, err := os.MkdirTemp(".", ".doctor-installed-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	dir, err = filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "edikt")
	build := exec.Command(goBinary, "build", "-ldflags=-X github.com/diktahq/edikt/tools/edikt/cmd.Version=1.2.3", "-o", binary, ".")
	build.Dir = ".."
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build installed fixture: %v\n%s", err, output)
	}
	if reason := checkCodexBinaryPath(t.TempDir(), binary); reason != codexhooks.DoctorOK {
		t.Skipf("ENFORCED command observation unavailable: checkout has an unsafe binary ancestor (%s)", reason)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	captured, err := os.ReadFile("../../../test/probes/results/spec031-evidence/D-first-payloads.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"none", "outside", "symlink", "directory", "oversized", "wrong event", "invalid JSON", "missing version"} {
		t.Run(fault, func(t *testing.T) {
			root, edikt := doctorHooksFixture(t)
			t.Setenv("PATH", dir)
			writeFile(t, filepath.Join(edikt, "current/SHA256SUMS"), fmt.Sprintf("%x  bin/edikt\n", sha256.Sum256(data)))
			transcript := filepath.Join(os.Getenv("CODEX_HOME"), "sessions/rollout.jsonl")
			line := `{"timestamp":"2026-11-05T13:56:19Z","ordinal":0,"type":"session_meta","payload":{"id":"01a1abff-052d-77c3-9e68-729ddabc6e8a","cli_version":"0.166.0","originator":"codex-tui","source":"cli","model_provider":"openai"}}` + "\n"
			writeFile(t, transcript, line+"invalid second line\n")
			switch fault {
			case "outside":
				transcript = filepath.Join(filepath.Dir(root), "outside.jsonl")
				writeFile(t, transcript, line)
			case "symlink":
				link := transcript + ".link"
				if err := os.Symlink(transcript, link); err != nil {
					t.Fatal(err)
				}
				transcript = link
			case "directory":
				transcript = filepath.Dir(transcript)
			case "oversized":
				writeFile(t, transcript, strings.Repeat(" ", 64<<10)+line)
			case "wrong event":
				writeFile(t, transcript, strings.Replace(line, "session_meta", "event_msg", 1))
			case "invalid JSON":
				writeFile(t, transcript, "{invalid}\n")
			case "missing version":
				writeFile(t, transcript, strings.Replace(line, `"cli_version":"0.166.0",`, "", 1))
			}
			// Replay the captured SessionStart and PreToolUse payload shapes,
			// changing only scratch paths. Both use the real CLI and writer.
			for _, item := range []struct{ name, event string }{{"session-start", "SessionStart"}, {"pre-tool-use", "PreToolUse"}} {
				var payload map[string]any
				for _, raw := range strings.Split(string(captured), "\n") {
					if strings.HasPrefix(raw, "{") {
						var candidate map[string]any
						if json.Unmarshal([]byte(raw), &candidate) == nil && candidate["hook_event_name"] == item.event {
							payload = candidate
							break
						}
					}
				}
				if payload == nil {
					t.Fatalf("captured %s payload absent", item.event)
				}
				payload["cwd"], payload["transcript_path"] = root, transcript
				raw, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				command := exec.Command(binary, "hook", "run", item.name, "--host", "codex")
				command.Dir, command.Stdin = root, bytes.NewReader(raw)
				if output, err := command.CombinedOutput(); err != nil {
					t.Fatalf("%s: %v\n%s", item.event, err, output)
				}
			}
			path, err := hookmatch.JournalPath()
			if err != nil {
				t.Fatal(err)
			}
			journal, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.Split(bytes.TrimSpace(journal), []byte("\n"))
			var record hookmatch.Record
			if len(lines) != 2 || json.Unmarshal(lines[0], &record) != nil || record.Event != "SessionStart" {
				t.Fatalf("expected one journal record per event: %s", journal)
			}
			want := "Codex hooks: ENFORCED"
			if fault == "none" {
				if record.CodexVersion != "0.166.0" || record.Detail != "" {
					t.Fatalf("missing measured version: %+v", record)
				}
			} else {
				want = "Codex hooks: DEGRADED (codex-version-unknown)"
				if record.CodexVersion != "" || !strings.HasPrefix(record.Detail, "codex-version-unknown: ") {
					t.Fatalf("unknown version lacks diagnosis: %+v", record)
				}
			}
			before := snapshotCodexHome(t, os.Getenv("CODEX_HOME"))
			command := exec.Command(binary, "doctor")
			command.Dir = root
			output, _ := command.CombinedOutput() // unrelated install warnings remain
			if !bytes.Contains(output, []byte(want)) || fault != "none" && bytes.Contains(output, []byte("Codex hooks: ENFORCED")) {
				t.Fatalf("missing %q:\n%s", want, output)
			}
			if snapshotCodexHome(t, os.Getenv("CODEX_HOME")) != before {
				t.Fatal("doctor wrote Codex home")
			}
			metadata, _ := codexhooks.InvocationMetadata(root, "1.2.3", "")
			for _, input := range []struct{ root, hash, version string }{{root, metadata.HooksFileHash, "1.2.4"}, {root, strings.Repeat("f", 64), "1.2.3"}, {resolvedTempDir(t), metadata.HooksFileHash, "1.2.3"}} {
				if evidence := readCodexHookEvidence(input.root, input.hash, input.version); evidence.CodexVersion != "" || evidence.SessionStart || evidence.PreToolUse {
					t.Fatalf("unrelated version evidence accepted: %+v", evidence)
				}
			}
		})
	}
}

func TestDoctorNewestSessionVersion(t *testing.T) {
	root, _ := doctorHooksFixture(t)
	metadata, err := codexhooks.InvocationMetadata(root, "1.2.3", "SessionStart")
	if err != nil {
		t.Fatal(err)
	}
	exit := 0
	appendStart := func(session, version, hash, pin string) {
		t.Helper()
		record := hookmatch.Record{Kind: hookmatch.KindHookRun, Hook: "session-start", Outcome: "hook-ran", SessionID: session, ExitCode: &exit, SessionMetadata: metadata}
		record.CodexVersion, record.HooksFileHash, record.EdiktVersion = version, hash, pin
		if err := hookmatch.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	read := func(want string) {
		t.Helper()
		if got := readCodexHookEvidence(root, metadata.HooksFileHash, "1.2.3"); got.CodexVersion != want {
			t.Fatalf("newest current version=%q, want %q", got.CodexVersion, want)
		}
	}
	appendStart("first", "0.166.0", metadata.HooksFileHash, "1.2.3")
	read("0.166.0")
	appendStart("different-edikt", "0.165.0", metadata.HooksFileHash, "1.2.4")
	appendStart("stale-hooks", "0.165.0", strings.Repeat("f", 64), "1.2.3")
	read("0.166.0")
	appendStart("unknown", "", metadata.HooksFileHash, "1.2.3")
	read("")
	appendStart("newer", "0.167.0", metadata.HooksFileHash, "1.2.3")
	read("0.167.0")
	appendStart("malformed", "0.166.0\nattack", metadata.HooksFileHash, "1.2.3")
	read("")
}

func TestDoctorPathAndReceiptChecks(t *testing.T) {
	root, edikt := doctorHooksFixture(t)
	binary := filepath.Join(root, "bin/edikt")
	writeFile(t, binary, "untrusted")
	if reason := checkCodexBinaryPath(root, binary); reason != codexhooks.DoctorBinaryUnsafe {
		t.Fatalf("repo binary: %s", reason)
	}
	outside := filepath.Join(filepath.Dir(root), "writable/edikt")
	writeFile(t, outside, "untrusted")
	if err := os.Chmod(outside, 0755); err != nil {
		t.Fatal(err)
	}
	// Make the ancestor writable explicitly; a per-user TMPDIR (macOS default) has no world-writable ancestor.
	if err := os.Chmod(filepath.Dir(outside), 0777); err != nil {
		t.Fatal(err)
	}
	if reason := checkCodexBinaryPath(root, outside); reason != codexhooks.DoctorBinaryUnsafe {
		t.Fatalf("writable ancestor: %s", reason)
	}
	if reason := checkCodexBinaryPath(root, "relative/edikt"); reason != codexhooks.DoctorBinaryUnsafe {
		t.Fatal(reason)
	}
	// A system executable provides a pass control outside temporary writable
	// ancestors. It is inspected only, never executed.
	if reason := checkCodexBinaryPath(root, "/bin/sh"); reason != codexhooks.DoctorOK {
		t.Fatalf("system executable path: %s", reason)
	}
	link := filepath.Join(filepath.Dir(root), "edikt-link")
	if err := os.Symlink(binary, link); err != nil {
		t.Fatal(err)
	}
	if reason := checkCodexBinaryPath(root, link); reason != codexhooks.DoctorBinaryUnsafe {
		t.Fatalf("symlink into repo: %s", reason)
	}
	// The receipt reader is independent of path safety and never executes a
	// binary. Exercise the existing install checksum format directly.
	data := []byte("installed binary")
	writeFile(t, outside, string(data))
	if reason := checkCodexBinaryReceipt(root, outside, edikt); reason != codexhooks.DoctorReceiptMissing {
		t.Fatal(reason)
	}
	writeFile(t, filepath.Join(edikt, "current/SHA256SUMS"), fmt.Sprintf("%x  bin/edikt\n", sha256.Sum256(data)))
	if reason := checkCodexBinaryReceipt(root, outside, edikt); reason != codexhooks.DoctorOK {
		t.Fatal(reason)
	}
	writeFile(t, outside, "replaced binary")
	if reason := checkCodexBinaryReceipt(root, outside, edikt); reason != codexhooks.DoctorReceiptMismatch {
		t.Fatal(reason)
	}
	writeFile(t, filepath.Join(edikt, "current/SHA256SUMS"), "malformed  bin/edikt\n")
	if reason := checkCodexBinaryReceipt(root, outside, edikt); reason != codexhooks.DoctorReceiptMissing {
		t.Fatal(reason)
	}
	// Even a trusted-looking executable name must not run from the repo.
	marker := binary + ".executed"
	writeFile(t, binary, "#!/bin/sh\necho ran > \"$0.executed\"\n")
	if err := os.Chmod(binary, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(binary))
	if _, reason, _ := observeCodexHookBinary(root, edikt, "1.2.3"); reason != codexhooks.DoctorBinaryUnsafe {
		t.Fatal(reason)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("repo binary executed: %v", err)
	}
}

func TestDoctorNeverWritesCodexHome(t *testing.T) {
	root, edikt := doctorHooksFixture(t)
	home := os.Getenv("CODEX_HOME")
	before := snapshotCodexHome(t, home)
	if !codexTrustPresent(root, home) {
		t.Fatal("measured trust layout not recognized")
	}
	fireDoctorHooks(t, root, "1.2.3")
	for range 2 {
		runCodexHooksCheck(root, edikt, &bytes.Buffer{})
	}
	if after := snapshotCodexHome(t, home); before != after {
		t.Fatalf("Codex home changed: %s / %s", before, after)
	}
	if err := os.Remove(filepath.Join(home, "config.toml")); err != nil {
		t.Fatal(err)
	}
	runCodexHooksCheck(root, edikt, &bytes.Buffer{})
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatalf("absent config was written: %v %v", entries, err)
	}
}

func snapshotCodexHome(t *testing.T, home string) string {
	t.Helper()
	var snapshot strings.Builder
	err := filepath.WalkDir(home, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(&snapshot, "%s %v %d\n", path, info.Mode(), info.ModTime().UnixNano())
		if !d.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&snapshot, "%x\n", sha256.Sum256(data))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot.String()
}

func TestDoctorVersionRange(t *testing.T) {
	for _, tc := range []struct {
		version string
		reason  codexhooks.DoctorReason
	}{{"", codexhooks.DoctorCodexUnknown}, {"0.166.0", codexhooks.DoctorOK}, {"0.165.0", codexhooks.DoctorCodexOutsideRange}, {"0.167.0", codexhooks.DoctorCodexOutsideRange}, {"0.166.0-rc1", codexhooks.DoctorCodexOutsideRange}} {
		checks := codexhooks.DoctorChecks{Enabled: true, RegistrationOK: true, TrustPresent: true, VersionMatches: true, CodexVersion: tc.version}
		if got := codexhooks.EvaluateDoctor(checks); got.Reason != tc.reason {
			t.Fatalf("%q: %+v", tc.version, got)
		}
	}
	root, edikt := doctorHooksFixture(t)
	// An update-cache version is not the installed/session version.
	writeFile(t, filepath.Join(os.Getenv("CODEX_HOME"), "version.json"), `{"latest_version":"0.166.0"}`)
	var out bytes.Buffer
	runCodexHooksCheck(root, edikt, &out)
	if !strings.Contains(out.String(), "Codex version: unknown") || strings.Contains(out.String(), "Codex hooks: ENFORCED") {
		t.Fatal(out.String())
	}
}

func TestDoctorShellRewriteDegraded(t *testing.T) {
	root, edikt := doctorHooksFixture(t)
	writeFile(t, filepath.Join(root, codexhooks.HooksPath), "rewritten through simulated shell")
	var out bytes.Buffer
	runCodexHooksCheck(root, edikt, &out)
	// Integrity faults keep repo-relative paths on their status line. The
	// checkout report separately names absolute roots and state-file keys.
	status, _, _ := strings.Cut(out.String(), "\n")
	if !strings.Contains(status, "Codex hooks: DEGRADED (protected-file-changed): .codex/hooks.json") || strings.Contains(status, root) {
		t.Fatal(out.String())
	}
}

func TestDoctorJournalFailureIsTyped(t *testing.T) {
	root, _ := doctorHooksFixture(t)
	metadata, err := codexhooks.InvocationMetadata(root, "1.2.3", "SessionStart")
	if err != nil {
		t.Fatal(err)
	}
	fireDoctorHooks(t, root, "1.2.3")
	p, err := hookmatch.JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("invalid json\n"); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if got := readCodexHookEvidence(root, metadata.HooksFileHash, "1.2.3"); got.Failure != codexhooks.DoctorJournalInvalid {
		t.Fatalf("corrupt evidence accepted: %+v", got)
	}
}

func TestDoctorTrustRead(t *testing.T) {
	root, _ := doctorHooksFixture(t)
	home := os.Getenv("CODEX_HOME")
	path := filepath.Join(home, "config.toml")
	baseline, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, content string
		trusted       bool
	}{
		{"measured layout", string(baseline), true},
		{"commented entries", "# " + strings.ReplaceAll(string(baseline), "\n", "\n# "), false},
		{"untrusted folder", strings.Replace(string(baseline), `trust_level = "trusted"`, `trust_level = "untrusted"`, 1), false},
		{"missing hook", strings.Replace(string(baseline), ":pre_tool_use:0:0", ":post_tool_use:0:0", 1), false},
		{"malformed hash", strings.Replace(string(baseline), strings.Repeat("a", 64), "not-a-hash", 1), false},
		{"duplicate tables", string(baseline) + string(baseline), false},
		{"headers inside string", "instructions = '''\n" + string(baseline) + "'''\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, path, tc.content)
			before := snapshotCodexHome(t, home)
			if got := codexTrustPresent(root, home); got != tc.trusted {
				t.Fatalf("trusted=%v want %v", got, tc.trusted)
			}
			if after := snapshotCodexHome(t, home); before != after {
				t.Fatal("trust read wrote Codex home")
			}
		})
	}
}

func TestDoctorHooksCommand(t *testing.T) {
	root, _ := doctorHooksFixture(t)
	before := snapshotCodexHome(t, os.Getenv("CODEX_HOME"))
	command := exec.Command(buildBinary(t), "doctor")
	command.Dir = root
	output, _ := command.CombinedOutput() // unrelated installation warnings affect the exit code
	for _, want := range []string{"Codex hooks: DEGRADED", "Codex version: unknown", codexhooks.ShellCoverageLabel, "journal: absent"} {
		if !bytes.Contains(output, []byte(want)) {
			t.Fatalf("missing %q in doctor output:\n%s", want, output)
		}
	}
	if after := snapshotCodexHome(t, os.Getenv("CODEX_HOME")); before != after {
		t.Fatal("doctor command wrote Codex home")
	}
}

func TestDoctorLastTypedFailure(t *testing.T) {
	root, edikt := doctorHooksFixture(t)
	fireDoctorHooks(t, root, "1.2.4")
	metadata, err := codexhooks.InvocationMetadata(root, "1.2.4", "")
	if err != nil {
		t.Fatal(err)
	}
	evidence := readCodexHookEvidence(root, metadata.HooksFileHash, "1.2.4")
	if evidence.Count != 2 || evidence.LastFailure != codexhooks.DoctorVersionMismatch || evidence.Failure != codexhooks.DoctorHookFailed || evidence.SessionStart {
		t.Fatalf("failed SessionStart became positive evidence: %+v", evidence)
	}
	var out bytes.Buffer
	runCodexHooksCheck(root, edikt, &out)
	if !strings.Contains(out.String(), "last typed failure: version-mismatch") {
		t.Fatal(out.String())
	}
}
