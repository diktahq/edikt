package codexhooks_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var errUnansweredPrompt = errors.New("session aborted: unanswered trust or hooks-review prompt")

// sessionHarness keeps both configuration and the working directory away
// from the caller's checkout and home. No host environment is inherited.
// Live sessions are reserved for owner sittings; these tests run shell stubs.
type sessionHarness struct {
	root string
	env  []string
}

func newSessionHarness(t *testing.T) sessionHarness {
	t.Helper()
	// The child shell reports its symlink-resolved $PWD (/var -> /private/var on macOS).
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=/usr/bin:/bin", "TERM=dumb", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "SKIP_INTEGRATION=1"}
	for _, entry := range []struct{ key, dir string }{
		{"HOME", "home"}, {"CODEX_HOME", "codex"}, {"TMPDIR", "tmp"},
		{"XDG_CONFIG_HOME", "xdg"}, {"EDIKT_HOME", "edikt"}, {"EDIKT_ROOT", "repo"},
	} {
		dir := filepath.Join(root, entry.dir)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		env = append(env, entry.key+"="+dir)
	}
	return sessionHarness{root: root, env: env}
}

// promptOutput is shared by stdout and stderr; os/exec serializes writes to
// the same comparable Writer. Match across writes, without waiting for a
// newline: an interactive prompt can otherwise hang forever before flushing.
type promptOutput struct {
	buffer bytes.Buffer
	cancel context.CancelCauseFunc
}

func (w *promptOutput) Write(p []byte) (int, error) {
	if w.buffer.Len()+len(p) > 1<<20 {
		err := errors.New("session output exceeds harness limit")
		w.cancel(err)
		return 0, err
	}
	n, err := w.buffer.Write(p)
	// Wording measured by the retained folder-trust and hooks-review probe.
	for _, prompt := range []string{"Trust this folder?", "Hooks need review"} {
		if bytes.Contains(w.buffer.Bytes(), []byte(prompt)) {
			w.cancel(errUnansweredPrompt)
		}
	}
	return n, err
}

func (h sessionHarness) run(ctx context.Context, executable string, args ...string) (string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	out := &promptOutput{cancel: cancel}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = filepath.Join(h.root, "repo")
	cmd.Env = h.env
	cmd.Stdout, cmd.Stderr = out, out
	// Also bound waiting for inherited pipes if a session leaves descendants.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if cause := context.Cause(ctx); cause != nil {
		return out.buffer.String(), cause
	}
	if err != nil {
		return out.buffer.String(), fmt.Errorf("session process: %w", err)
	}
	if out.buffer.Len() == 0 {
		return "", errors.New("session produced no output; prompt behavior unmeasured")
	}
	return out.buffer.String(), nil
}

func TestHarnessScratchHomeAndPromptAbort(t *testing.T) {
	// Poison caller configuration. The child must receive none of it.
	caller := t.TempDir()
	for _, rel := range []string{"AGENTS.md", ".agents/skills/poison/SKILL.md", ".codex/hooks.json", ".codex/config.toml"} {
		path := filepath.Join(caller, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("host poison"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", caller)
	t.Setenv("CODEX_HOME", filepath.Join(caller, ".codex"))
	t.Setenv("XDG_CONFIG_HOME", caller)
	t.Setenv("BASH_ENV", filepath.Join(caller, "AGENTS.md"))
	t.Setenv("HARNESS_HOST_POISON", "inherited")
	h := newSessionHarness(t)
	for _, entry := range h.env {
		key, dir, _ := strings.Cut(entry, "=")
		switch key {
		case "HOME", "CODEX_HOME", "TMPDIR", "XDG_CONFIG_HOME", "EDIKT_HOME", "EDIKT_ROOT":
			if !strings.HasPrefix(dir, h.root+string(os.PathSeparator)) {
				t.Fatalf("%s escaped scratch root: %s", key, dir)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("%s not empty: %v %v", key, entries, err)
			}
		}
	}
	t.Run("child isolation and ordinary output", func(t *testing.T) {
		out, err := h.run(t.Context(), "/bin/sh", "-c", `printf '%s\n' "$HOME" "$CODEX_HOME" "$PWD" "${HARNESS_HOST_POISON-unset}" "${BASH_ENV-unset}"`)
		want := strings.Join([]string{filepath.Join(h.root, "home"), filepath.Join(h.root, "codex"), filepath.Join(h.root, "repo"), "unset", "unset", ""}, "\n")
		if err != nil || out != want {
			t.Fatalf("child environment: %q, %v; want %q", out, err, want)
		}
	})
	for _, prompt := range []string{"Trust this folder?", "Hooks need review"} {
		for _, channel := range []string{"stdout", "stderr"} {
			t.Run(prompt+" "+channel, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				// No newline, no exit: only prompt detection can stop this stub
				// before the deadline. No external descendants are started.
				script := `printf '%s' "$1"; while :; do :; done`
				if channel == "stderr" {
					script = `printf '%s' "$1" >&2; while :; do :; done`
				}
				out, err := h.run(ctx, "/bin/sh", "-c", script, "stub", prompt)
				if !errors.Is(err, errUnansweredPrompt) || out != prompt || ctx.Err() != nil {
					t.Fatalf("prompt did not abort running process: %q %v (deadline %v)", out, err, ctx.Err())
				}
			})
		}
		t.Run(prompt+" split writes", func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			out := &promptOutput{cancel: cancel}
			for _, b := range []byte(prompt) {
				if _, err := out.Write([]byte{b}); err != nil {
					t.Fatal(err)
				}
			}
			if !errors.Is(context.Cause(ctx), errUnansweredPrompt) {
				t.Fatal("split prompt missed")
			}
		})
	}
	t.Run("empty and failed processes", func(t *testing.T) {
		for _, script := range []string{"exit 0", "printf failure; exit 7"} {
			if _, err := h.run(t.Context(), "/bin/sh", "-c", script); err == nil {
				t.Fatalf("unobserved or failed session accepted: %s", script)
			}
		}
	})
}
