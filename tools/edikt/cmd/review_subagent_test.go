package cmd

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/review"
)

// The double receives only the directory named in the fixed instruction. It
// reads the public inputs, rather than getting the author's session or nonces.
func stubReviewSubagent(t *testing.T, run string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(run, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	id, ok := strings.CutPrefix(lines[0], "Run: ")
	if !ok || id == "" {
		t.Fatal("README has no run id")
	}
	var nonces []string
	for _, line := range lines {
		if !strings.HasPrefix(line, "parts/") {
			continue
		}
		part, err := os.ReadFile(filepath.Join(run, line))
		if err != nil {
			t.Fatal(err)
		}
		_, nonce, found := strings.Cut(string(part), "\nnonce: ")
		if !found || strings.TrimSpace(nonce) == "" {
			t.Fatal("part has no nonce", line)
		}
		nonces = append(nonces, strings.TrimSpace(nonce))
	}
	if len(nonces) < 2 {
		t.Fatal("fixture must exercise multiple parts")
	}
	v := review.Verdict{RunID: id, Status: "clean", PartsRead: nonces,
		RecordsOpenedFromIndex: []string{}, Findings: []review.Finding{},
		Resolutions: []review.Resolution{}, Summary: "stub read every part"}
	reply, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(reply, '\n')
}

func TestReviewSubagentFlowFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		kind, reason string
		code         int
	}{
		{"valid", "clean", 0},
		{"tampered-schema", "unknown field", 21},
		{"tampered-run-id", "run-id-mismatch", 21},
		{"tampered-nonce", "incomplete", 21},
		{"no-reply", "no such file", 21},
		{"empty-reply", "no verdict", 21},
		{"unissued", "no issued run", 21},
		{"consumed", "run-id-consumed", 21},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			r := reviewFixture(t, "codex:\n  review:\n    route: subagent\n", "Code MUST be safe.")
			reviewPut(t, r, "docs/architecture/invariants/INV-001-rule.md", "---\nid: INV-001\nstatus: active\n---\n## Statement\nCode MUST be safe.\n"+strings.Repeat("Context text.\n", 650))
			reviewSave(t, r)
			reviewGit(t, r, "update-ref", "refs/heads/main", "HEAD")
			reviewPut(t, r, "code.go", "changed again\n")
			if code, out := reviewCall(t, "route", "--host", "codex"); code != 0 || out != "subagent\n" {
				t.Fatalf("route: %d %q", code, out)
			}
			if code, out := reviewCall(t, "prepare"); code != 10 {
				t.Fatal(code, out)
			}
			s := reviewIssued(t, r)
			run := filepath.Join(r, ".edikt/state/review/run/local")
			reply := stubReviewSubagent(t, run)
			switch tc.kind {
			case "tampered-schema":
				reply = bytes.Replace(reply, []byte(`"status": "clean"`), []byte(`"status": "clean", "force": "must"`), 1)
			case "tampered-run-id":
				reply = bytes.ReplaceAll(reply, []byte(s.RunID), []byte("unissued"))
			case "tampered-nonce":
				reply = bytes.ReplaceAll(reply, []byte(s.Input.Parts[0].Nonce), []byte("not-issued"))
			case "empty-reply":
				reply = nil
			}
			path := filepath.Join(run, "subagent-verdict.json")
			// Relay the returned bytes with a file write, without reserializing.
			if tc.kind != "no-reply" {
				if err := os.WriteFile(path, reply, 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"record", "--host", "codex", "--dispatch-out", path, "--dispatch-exit", "0"}
			if tc.kind == "consumed" {
				if code, out := reviewCall(t, args...); code != 0 || out != "clean\n" {
					t.Fatal("first record", code, out)
				}
			}
			if tc.kind == "unissued" {
				if err := os.Remove(filepath.Join(run, "run.json")); err != nil {
					t.Fatal(err)
				}
			}
			code, out := reviewCall(t, args...)
			if code != tc.code || !strings.Contains(out, tc.reason) {
				t.Fatalf("record: %d %q; want %d naming %q", code, out, tc.code, tc.reason)
			}
			if tc.kind != "no-reply" {
				saved, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(saved, reply) {
					t.Fatal("record changed relayed bytes", err)
				}
			}
			// Check persisted outcomes, not merely the command's display.
			results, err := filepath.Glob(filepath.Join(r, ".edikt/state/review/results/*.json"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == "unissued" || tc.kind == "tampered-run-id" {
				if len(results) != 0 {
					t.Fatal("unissued reply stored a result")
				}
				return
			}
			if len(results) != 1 || !reviewIssued(t, r).Consumed {
				t.Fatal("issued run did not record exactly one result and consume", results)
			}
			data, err := os.ReadFile(results[0])
			if err != nil {
				t.Fatal(err)
			}
			var result review.Result
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			want := tc.code
			if tc.kind == "consumed" {
				want = 0 // replay must preserve the first result, not replace it
			}
			if result.Code != want || (want == 21 && result.Outcome == "clean") {
				t.Fatal("bad persisted outcome", result)
			}
		})
	}
}

func reviewRouteSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[path] = string(data)
		} else {
			files[path] = "directory"
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestReviewRouteVerb(t *testing.T) {
	for _, tc := range []struct {
		name, config, ci, actions, want string
		args                            []string
	}{
		{name: "default", want: "launcher\n"},
		{name: "auto", config: "codex:\n  review:\n    route: auto\n", want: "launcher\n"},
		{name: "explicit", config: "codex:\n  review:\n    route: subagent\n", want: "subagent\n"},
		{name: "launcher", config: "codex:\n  review:\n    route: launcher\n", want: "launcher\n"},
		{name: "unattended", config: "codex:\n  review:\n    route: subagent\n", args: []string{"--unattended"}, want: "launcher\n"},
		{name: "CI", config: "codex:\n  review:\n    route: subagent\n", ci: "true", want: "launcher\n"},
		{name: "actions", config: "codex:\n  review:\n    route: subagent\n", actions: "true", want: "launcher\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reviewFixture(t, tc.config, "Code MUST be safe.")
			t.Setenv("CI", tc.ci)
			t.Setenv("GITHUB_ACTIONS", tc.actions)
			before := reviewRouteSnapshot(t, r)
			home := reviewRouteSnapshot(t, os.Getenv("HOME"))
			out, diagnostic, err := runCmdSplit(t, append([]string{"review", "route", "--host", "codex"}, tc.args...)...)
			if err != nil || out != tc.want || diagnostic != "" {
				t.Fatalf("route = %q, %q, %v; want %q", out, diagnostic, err, tc.want)
			}
			if !maps.Equal(before, reviewRouteSnapshot(t, r)) || !maps.Equal(home, reviewRouteSnapshot(t, os.Getenv("HOME"))) {
				t.Fatal("route wrote project or installation files")
			}
		})
	}
	for _, config := range []string{"codex: [", "codex: null\n", "codex:\n  review: null\n", "codex:\n  review:\n    route: null\n", "codex:\n  review:\n    route: bogus\n"} {
		t.Run("invalid-"+config, func(t *testing.T) {
			reviewFixture(t, config, "Code MUST be safe.")
			if code, out := reviewCall(t, "route", "--host", "codex"); code != 21 || !strings.Contains(out, "not-reviewed") {
				t.Fatal(code, out)
			}
		})
	}
	t.Run("arguments-and-invoker", func(t *testing.T) {
		reviewFixture(t, "", "Code MUST be safe.")
		for _, args := range [][]string{{"route"}, {"route", "--host", "other"}, {"route", "--host", "codex", "extra"}, {"route", "--host", "codex", "--bad"}} {
			if code, out := reviewCall(t, args...); code != 21 || !strings.Contains(out, "not-reviewed") {
				t.Fatal(args, code, out)
			}
		}
		t.Setenv("EDIKT_INVOKER", "")
		cmd := exec.Command(buildBinary(t), "review", "route", "--host", "codex")
		cmd.Stdin = strings.NewReader("pipe\n")
		out, err := cmd.CombinedOutput()
		if !isExitCode(err, 4) || !strings.Contains(string(out), "without identifying its caller") {
			t.Fatal("route bypassed invoker declaration", string(out), err)
		}
	})
}
