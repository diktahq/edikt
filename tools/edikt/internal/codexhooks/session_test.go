package codexhooks_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/hook"
	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/render"
	"github.com/diktahq/edikt/tools/edikt/model"
)

func isolated(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDIKT_HOME", filepath.Join(home, ".edikt"))
	t.Setenv("EDIKT_ROOT", "")
	return t.TempDir()
}
func put(t *testing.T, root, rel, data string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) string {
	t.Helper()
	root := isolated(t)
	put(t, root, ".edikt/config.yaml", "edikt_version: v1.2.3\n")
	if err := codexhooks.Compile(root, true); err != nil {
		t.Fatal(err)
	}
	block, err := render.RenderAgents(render.AgentsView{HostDir: adapter.HostDir})
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "AGENTS.md", "# User instructions\n\n"+block+"\nUse npm.\n")
	if err := codexhooks.WriteIntegrity(root, []string{codexhooks.HooksPath, codexhooks.MarkerPath, "AGENTS.md"}); err != nil {
		t.Fatal(err)
	}
	return root
}
func dispatchSession(t *testing.T, root, version string, journal func(hookmatch.Record) error) (string, []hookmatch.Record) {
	t.Helper()
	var out, stderr bytes.Buffer
	var records []hookmatch.Record
	raw, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": "session-test", "cwd": root, "source": "startup"})
	code := hook.Dispatch(hook.Options{Host: adapter.CodexHost, Name: "session-start", Version: version, Stdin: bytes.NewReader(raw), Stdout: &out, Stderr: &stderr, Journal: func(r hookmatch.Record) error {
		records = append(records, r)
		if journal != nil {
			return journal(r)
		}
		return nil
	}})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stderr=%s", code, &stderr)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &wire); err != nil {
		t.Fatalf("payload %q: %v", out.String(), err)
	}
	if len(wire) != 1 {
		t.Fatalf("status must be the sole channel: %s", &out)
	}
	var line string
	if err := json.Unmarshal(wire["systemMessage"], &line); err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("journal records=%d, want exactly one", len(records))
	}
	return line, records
}
func TestStatusLineMatrix(t *testing.T) {
	for _, tc := range []struct{ name, version, change, want string }{
		{"matching", "1.2.3", "", ""},
		{"pin mismatch", "1.2.4", "", "version-mismatch"},
		{"fresh render mismatch", "1.2.3", "hooks", "hooks-file-stale"},
		{"protected file changed", "1.2.3", "protected", "protected-file-changed"},
		{"outside managed block", "1.2.3", "outside", ""},
		{"inside managed block", "1.2.3", "inside", "protected-file-changed"},
		{"record missing", "1.2.3", "missing", "integrity-record-missing"},
		{"record invalid", "1.2.3", "invalid", "internal-error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			switch tc.change {
			case "hooks":
				put(t, root, codexhooks.HooksPath, "{}\n")
				if err := codexhooks.WriteIntegrity(root, []string{codexhooks.HooksPath, codexhooks.MarkerPath, "AGENTS.md"}); err != nil {
					t.Fatal(err)
				}
			case "protected":
				put(t, root, "AGENTS.md", "rewritten\n")
			case "outside", "inside":
				data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
				if err != nil {
					t.Fatal(err)
				}
				updated := strings.Replace(string(data), "Use npm.", "Use pnpm.", 1)
				if tc.change == "inside" {
					updated = strings.Replace(string(data), "### How to work here", "### Changed instructions", 1)
				} else {
					updated = "User preface.\n" + updated
				}
				if updated == string(data) {
					t.Fatal("fixture edit did not change AGENTS.md")
				}
				put(t, root, "AGENTS.md", updated)
			case "missing":
				p, err := codexhooks.IntegrityPath(root)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
			case "invalid":
				p, err := codexhooks.IntegrityPath(root)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			line, rs := dispatchSession(t, root, tc.version, nil)
			if tc.want == "" {
				if rs[0].Outcome != "hook-ran" {
					t.Fatalf("wrong typed outcome: %+v", rs[0])
				}
				if !regexp.MustCompile(`^edikt: session hook ran \(edikt v1\.2\.3, [A-Za-z0-9_-]{32}\)$`).MatchString(line) {
					t.Fatalf("line=%q", line)
				}
			} else if !strings.HasPrefix(line, "edikt: DEGRADED ("+tc.want+")") {
				t.Fatalf("line=%q", line)
			}
			if tc.want != "" && rs[0].Outcome != tc.want {
				t.Fatalf("wrong typed outcome: %+v", rs[0])
			}
			if strings.Contains(line, root) || len(line) > 1200 || strings.ContainsAny(line, "\r\n") {
				t.Fatalf("unsafe line=%q", line)
			}
		})
	}
}

// These are resolved SessionStart outcomes, with the baseline written by fixture.
func TestIntegrityManagedBlockBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		edit    func(string) string
		changed bool
	}{
		{"edit after block", func(s string) string { return strings.Replace(s, "Use npm.", "Use pnpm.", 1) }, false},
		{"marker-like user lines", func(s string) string { return "[edikt:agents:start]: # note\n" + s + "[edikt:agents:end]: # note\n" }, false},
		{"exact quoted marker", func(s string) string { return s + "[edikt:agents:start]: #\n" }, true},
		{"duplicate block", func(s string) string { return s + s }, true},
		{"block removed", func(string) string { return "# User instructions\nUse npm.\n" }, true},
		{"CRLF outside", func(s string) string {
			return strings.Replace(strings.Replace(s, "# User instructions\n\n", "# User instructions\r\n\r\n", 1), "Use npm.\n", "Use npm.\r\n", 1)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
			if err != nil {
				t.Fatal(err)
			}
			updated := tc.edit(string(data))
			if updated == string(data) {
				t.Fatal("fixture edit made no change")
			}
			put(t, root, "AGENTS.md", updated)
			line, records := dispatchSession(t, root, "1.2.3", nil)
			if tc.changed {
				if line != "edikt: DEGRADED (protected-file-changed): AGENTS.md" || records[0].Outcome != "protected-file-changed" {
					t.Fatalf("%q %+v", line, records)
				}
			} else if !strings.HasPrefix(line, "edikt: session hook ran (") || records[0].Outcome != "hook-ran" {
				t.Fatalf("outside edit degraded integrity: %q %+v", line, records)
			}
		})
	}
}

func TestShellRewriteDetectedAsDegraded(t *testing.T) {
	root := fixture(t)
	// Static shell text, with the scratch path supplied as a separate argv.
	if out, err := exec.Command("/bin/sh", "-c", `printf '%s\n' 'shell rewrite; $(untrusted)' > "$1"`, "fixture", filepath.Join(root, "AGENTS.md")).CombinedOutput(); err != nil {
		t.Fatalf("shell rewrite: %v %s", err, out)
	}
	line, rs := dispatchSession(t, root, "1.2.3", nil)
	if line != "edikt: DEGRADED (protected-file-changed): AGENTS.md" || len(rs[0].ProtectedPaths) != 1 || rs[0].ProtectedPaths[0] != "AGENTS.md" {
		t.Fatalf("%q %+v", line, rs)
	}
}

func TestIntegrityDetectsReanchoredManagedBlock(t *testing.T) {
	root := fixture(t)
	// The real renderer supplies a changed block with a valid inline anchor.
	// The external snapshot must still detect replacement of the managed text.
	block, err := render.RenderAgents(render.AgentsView{HostDir: ".changed"})
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "AGENTS.md", block)
	line, records := dispatchSession(t, root, "1.2.3", nil)
	if line != "edikt: DEGRADED (protected-file-changed): AGENTS.md" || records[0].Outcome != "protected-file-changed" {
		t.Fatalf("replacement escaped external snapshot: %q %+v", line, records)
	}
}

func TestIntegrityRecordWrittenOutsideRepo(t *testing.T) {
	root := isolated(t)
	put(t, root, "AGENTS.md", "# User instructions\nUse npm.\n")
	put(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: true\nedikt_version: v1.2.3\n")
	var out bytes.Buffer
	if _, err := govrun.RunTwoPhase(govrun.TwoPhaseOptions{ProjectRoot: root, NoWait: true, OnLoss: "accept", Stdout: &out, Stderr: &out}, model.RealClock{}); err != nil {
		t.Fatalf("%v: %s", err, &out)
	}
	p, err := codexhooks.IntegrityPath(root)
	if err != nil {
		t.Fatal(err)
	}
	// IntegrityPath resolves symlinks (/var -> /private/var on macOS), so compare against resolved bases.
	stateHome, err := filepath.EvalSymlinks(os.Getenv("EDIKT_HOME"))
	if err != nil {
		t.Fatal(err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, filepath.Join(stateHome, "state")+string(os.PathSeparator)) || strings.HasPrefix(p, resolvedRoot+string(os.PathSeparator)) {
		t.Fatalf("record path %s", p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		SchemaVersion int               `json:"schema_version"`
		Files         map[string]string `json:"files"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record.SchemaVersion != 1 || len(record.Files) < 4 {
		t.Fatalf("incomplete record %s", data)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(record.Files["AGENTS.md"]) {
		t.Fatal("managed instruction block hash missing")
	}
	for _, rel := range []string{codexhooks.HooksPath, ".agents/skills/edikt-review/SKILL.md"} {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if record.Files[rel] != fmt.Sprintf("%x", sha256.Sum256(b)) {
			t.Fatalf("hash missing/wrong: %s", rel)
		}
	}
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("permissions %v %v", st, err)
	}
	before := append([]byte(nil), data...)
	if _, err := govrun.RunTwoPhase(govrun.TwoPhaseOptions{ProjectRoot: root, NoWait: true, CheckOnly: true, Stdout: &out, Stderr: &out}, model.RealClock{}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("check changed record")
	}
	agents, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agents), "Use npm.") {
		t.Fatal("compile lost user instructions")
	}
	put(t, root, "AGENTS.md", strings.Replace(string(agents), "Use npm.", "Use pnpm.", 1))
	line, records := dispatchSession(t, root, "1.2.3", nil)
	if records[0].Outcome != "hook-ran" || !strings.HasPrefix(line, "edikt: session hook ran (") {
		t.Fatalf("compile snapshot included user instructions: %q %+v", line, records)
	}
}
func TestEnumValidatedReplay(t *testing.T) {
	for _, hostile := range []string{"", "forged\nrun $(attack)", strings.Repeat("x", 5000)} {
		line := codexhooks.ReplayStatus(hookmatch.Record{Outcome: hostile, Detail: hostile, SessionMetadata: hookmatch.SessionMetadata{EdiktVersion: hostile, Nonce: hostile, ProtectedPaths: []string{hostile}}})
		if line != "edikt: DEGRADED (internal-error)" {
			t.Fatalf("unvalidated replay %q", line)
		}
	}
	line := codexhooks.ReplayStatus(hookmatch.Record{Outcome: "protected-file-changed", Detail: "untrusted", SessionMetadata: hookmatch.SessionMetadata{ProtectedPaths: []string{"../escape", "/absolute", "ok\nattack"}}})
	if line != "edikt: DEGRADED (internal-error)" {
		t.Fatalf("unsafe paths replayed: %q", line)
	}
}
func TestOutcomesUseExistingJournal(t *testing.T) {
	root := fixture(t)
	put(t, root, "AGENTS.md", "changed")
	_, rs := dispatchSession(t, root, "1.2.3", hookmatch.Append)
	summary, err := hookmatch.ReadSummary()
	if err != nil || summary.Total != 1 || summary.ByOutcome["protected-file-changed"] != 1 || summary.Suppressed != 1 {
		t.Fatalf("summary %+v err=%v records=%+v", summary, err, rs)
	}
}
func TestSessionStartLineAndEnumReasons(t *testing.T) {
	TestStatusLineMatrix(t)
	TestEnumValidatedReplay(t)
}
func TestSessionStartJournalRecord(t *testing.T) {
	root := fixture(t)
	line, rs := dispatchSession(t, root, "1.2.3", hookmatch.Append)
	r := rs[0]
	b, err := os.ReadFile(filepath.Join(root, codexhooks.HooksPath))
	if err != nil {
		t.Fatal(err)
	}
	if r.Event != "SessionStart" || r.EdiktVersion != "1.2.3" || r.HooksFileHash != fmt.Sprintf("%x", sha256.Sum256(b)) || r.Nonce == "" || r.SessionID != "session-test" || r.Outcome != "hook-ran" {
		t.Fatalf("incomplete record %+v", r)
	}
	p, err := hookmatch.JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != 1 {
		t.Fatalf("records=%d", len(lines))
	}
	var persisted hookmatch.Record
	if err := json.Unmarshal(lines[0], &persisted); err != nil {
		t.Fatal(err)
	}
	if got := codexhooks.ReplayStatus(persisted); got != line {
		t.Fatalf("replay %q want %q", got, line)
	}
}
func TestSessionStartSizeCap(t *testing.T) {
	root := fixture(t)
	line, _ := dispatchSession(t, root, strings.Repeat("x", 5000)+"\n$(attack)", nil)
	if line != "edikt: DEGRADED (internal-error)" {
		t.Fatalf("unsafe version %q", line)
	}
	for _, r := range []hookmatch.Record{
		{Outcome: "hook-ran", SessionMetadata: hookmatch.SessionMetadata{EdiktVersion: strings.Repeat("x", 5000), Nonce: "nonce"}},
		{Outcome: "protected-file-changed", SessionMetadata: hookmatch.SessionMetadata{ProtectedPaths: []string{strings.Repeat("x", 5000)}}},
	} {
		if line := codexhooks.ReplayStatus(r); len(line) > 1200 || strings.ContainsAny(line, "\r\n") {
			t.Fatalf("unbounded %q", line)
		}
	}
	paths := make([]string, 100)
	for i := range paths {
		paths[i] = fmt.Sprintf(".agents/skills/skill-%d/SKILL.md", i)
	}
	bounded := codexhooks.ReplayStatus(hookmatch.Record{Outcome: "protected-file-changed", SessionMetadata: hookmatch.SessionMetadata{ProtectedPaths: paths}})
	if len(bounded) > 1200 || !strings.HasPrefix(bounded, "edikt: DEGRADED (protected-file-changed): ") || !strings.HasSuffix(bounded, "(additional paths omitted)") {
		t.Fatalf("many changes lost the integrity reason or exceeded the cap: %q", bounded)
	}
}

func TestSessionStartJournalUnavailable(t *testing.T) {
	root := fixture(t)
	line, _ := dispatchSession(t, root, "1.2.3", func(hookmatch.Record) error { return errors.New("hostile\n$(attack)") })
	if line != "edikt: DEGRADED (internal-error)" {
		t.Fatalf("journal failure claimed success: %q", line)
	}
}

func TestIntegrityRecordRejectsUnsafeState(t *testing.T) {
	for _, kind := range []string{"relative", "inside", "state-link", "record-directory-link", "record-directory-dot-prefix-link"} {
		t.Run(kind, func(t *testing.T) {
			root := fixture(t)
			home := os.Getenv("EDIKT_HOME")
			switch kind {
			case "relative":
				t.Setenv("EDIKT_HOME", "relative")
			case "inside":
				t.Setenv("EDIKT_HOME", filepath.Join(root, ".edikt"))
			case "state-link":
				state := filepath.Join(t.TempDir(), "state")
				if err := os.Symlink(root, state); err != nil {
					t.Fatal(err)
				}
				t.Setenv("EDIKT_HOME", filepath.Dir(state))
			case "record-directory-link", "record-directory-dot-prefix-link":
				dir := filepath.Join(home, "state", "protected-generated")
				old := dir + "-original"
				if err := os.Rename(dir, old); err != nil {
					t.Fatal(err)
				}
				target := root
				if kind == "record-directory-dot-prefix-link" {
					target = filepath.Join(root, "..cache")
					if err := os.Mkdir(target, 0700); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink(target, dir); err != nil {
					t.Fatal(err)
				}
			}
			if err := codexhooks.WriteIntegrity(root, []string{codexhooks.HooksPath}); err == nil {
				t.Fatal("unsafe state accepted")
			}
			if got, _ := codexhooks.CheckIntegrity(root); got != hookmatch.SessionInternalError {
				t.Fatalf("outcome %v", got)
			}
			var out, stderr bytes.Buffer
			raw, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": "session-test", "cwd": root})
			code := hook.Dispatch(hook.Options{Host: adapter.CodexHost, Name: "session-start", Version: "1.2.3", Stdin: bytes.NewReader(raw), Stdout: &out, Stderr: &stderr})
			var payload struct {
				Message string `json:"systemMessage"`
			}
			if err := json.Unmarshal(out.Bytes(), &payload); err != nil || code != 0 || stderr.Len() != 0 || payload.Message != "edikt: DEGRADED (internal-error)" {
				t.Fatalf("unsafe-state dispatch: %d %s %s %v", code, &out, &stderr, err)
			}
		})
	}
}

func TestIntegrityRecordPerProjectAndStrictSchema(t *testing.T) {
	root := fixture(t)
	other := t.TempDir()
	if err := codexhooks.Compile(other, true); err != nil {
		t.Fatal(err)
	}
	if err := codexhooks.WriteIntegrity(other, []string{codexhooks.HooksPath}); err != nil {
		t.Fatal(err)
	}
	first, err := codexhooks.IntegrityPath(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := codexhooks.IntegrityPath(other)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("project records collide")
	}
	data, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "{}", `{"schema_version":2,"files":{}}`, string(data) + "{}", strings.Replace(string(data), "AGENTS.md", "../escape", 1), strings.Replace(string(data), `"schema_version": 1`, `"extra":true,"schema_version":1`, 1)} {
		if err := os.WriteFile(first, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if got, _ := codexhooks.CheckIntegrity(root); got != hookmatch.SessionInternalError {
			t.Fatalf("accepted invalid record: %q %v", bad, got)
		}
	}
	if got, _ := codexhooks.CheckIntegrity(other); got != hookmatch.SessionRan {
		t.Fatal("other project's record changed")
	}
}

func TestIntegrityDetectsMissingAndLinkedProtectedOutput(t *testing.T) {
	for _, kind := range []string{"missing", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := fixture(t)
			path := filepath.Join(root, "AGENTS.md")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if kind == "symlink" {
				outside := filepath.Join(t.TempDir(), "instructions")
				if err := os.WriteFile(outside, []byte("generated instructions\n"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			}
			line, _ := dispatchSession(t, root, "1.2.3", nil)
			if line != "edikt: DEGRADED (protected-file-changed): AGENTS.md" {
				t.Fatalf("unreported %s: %q", kind, line)
			}
		})
	}
}

func TestSessionStartRepeatedSourcesJournalOnce(t *testing.T) {
	root := fixture(t)
	var initialNonce string
	for _, source := range []string{"startup", "compact", "resume"} {
		var out, stderr bytes.Buffer
		if source == "resume" {
			put(t, root, "AGENTS.md", "changed after startup")
		}
		raw, _ := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": "session-test", "cwd": root, "source": source})
		code := hook.Dispatch(hook.Options{Host: adapter.CodexHost, Name: "session-start", Version: "1.2.3", Stdin: bytes.NewReader(raw), Stdout: &out, Stderr: &stderr})
		if code != 0 || stderr.Len() != 0 {
			t.Fatalf("%s: code=%d stderr=%s", source, code, &stderr)
		}
		var wire struct {
			Message string `json:"systemMessage"`
		}
		if err := json.Unmarshal(out.Bytes(), &wire); err != nil {
			t.Fatal(err)
		}
		if source == "resume" {
			if wire.Message != "edikt: DEGRADED (protected-file-changed): AGENTS.md" {
				t.Fatalf("resume failed fresh check: %q", wire.Message)
			}
		} else {
			re := regexp.MustCompile(`^edikt: session hook ran \(edikt v1\.2\.3, ([A-Za-z0-9_-]{32})\)$`)
			match := re.FindStringSubmatch(wire.Message)
			if len(match) != 2 {
				t.Fatalf("bad status %q", wire.Message)
			}
			if initialNonce == "" {
				initialNonce = match[1]
			} else if initialNonce != match[1] {
				t.Fatal("nonce changed within the session")
			}
		}
		p, err := hookmatch.JournalPath()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if lines := bytes.Split(bytes.TrimSpace(data), []byte("\n")); len(lines) != 1 {
			t.Fatalf("%s wrote %d records", source, len(lines))
		}
	}
}

func TestSessionStartReplaysPastMalformedJournalLine(t *testing.T) {
	root := fixture(t)
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	record := hookmatch.Record{Kind: hookmatch.KindHookRun, Hook: "session-start", Outcome: "hook-ran", SessionID: "session-test", SessionMetadata: hookmatch.SessionMetadata{Event: "SessionStart", EdiktVersion: "1.2.3", Nonce: strings.Repeat("a", 32), ProjectRootHash: fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))}}
	later, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	earlier := record
	earlier.SessionID = "another-session"
	first, err := json.Marshal(earlier)
	if err != nil {
		t.Fatal(err)
	}
	data := append(append(append(first, '\n'), []byte("{torn\n")...), append(later, '\n')...)
	path, err := hookmatch.JournalPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	raw, err := json.Marshal(map[string]string{"hook_event_name": "SessionStart", "session_id": "session-test", "cwd": root})
	if err != nil {
		t.Fatal(err)
	}
	code := hook.Dispatch(hook.Options{Host: adapter.CodexHost, Name: "session-start", Version: "1.2.3", Stdin: bytes.NewReader(raw), Stdout: &out, Stderr: &stderr})
	var payload map[string]string
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil || code != 0 || stderr.Len() != 0 || len(payload) != 1 || payload["systemMessage"] != "edikt: session hook ran (edikt v1.2.3, "+strings.Repeat("a", 32)+")" {
		t.Fatalf("torn line hid later session: %d %s %s %v", code, &out, &stderr, err)
	}
	indexData, err := os.ReadFile(filepath.Join(filepath.Dir(path), "session-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		LastLookup *hookmatch.SessionLookupStats `json:"last_lookup"`
	}
	if err := json.Unmarshal(indexData, &index); err != nil || index.LastLookup == nil || index.LastLookup.Malformed != 1 {
		t.Fatalf("missing skipped-line measurement: %s %v", indexData, err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, data) {
		t.Fatal("SessionStart wrote a duplicate heartbeat")
	}
}
