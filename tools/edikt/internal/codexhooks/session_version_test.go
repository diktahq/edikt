package codexhooks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validSessionMeta = `{"timestamp":"2026-11-05T13:56:19Z","ordinal":0,"type":"session_meta","payload":{"id":"session-test","cli_version":"0.166.0","originator":"codex-tui","source":"cli","model_provider":"openai"}}` + "\n"

func TestSessionCodexVersionStrict(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		valid      bool
	}{
		{"measured metadata", validSessionMeta, true},
		{"first line only", validSessionMeta + "invalid second line", true},
		{"not session_meta", strings.Replace(validSessionMeta, "session_meta", "event_msg", 1), false},
		{"invalid JSON", "{oops}\n", false},
		{"missing version", "{\"type\":\"session_meta\",\"payload\":{}}\n", false},
		{"null version", "{\"type\":\"session_meta\",\"payload\":{\"cli_version\":null}}\n", false},
		{"numeric version", "{\"type\":\"session_meta\",\"payload\":{\"cli_version\":166}}\n", false},
		{"duplicate version", strings.Replace(validSessionMeta, `"cli_version":"0.166.0"`, `"cli_version":"0.165.0","cli_version":"0.166.0"`, 1), false},
		{"duplicate type", strings.Replace(validSessionMeta, `"type":"session_meta"`, `"type":"event_msg","type":"session_meta"`, 1), false},
		{"case alias", strings.Replace(validSessionMeta, `"type":"session_meta"`, `"type":"event_msg","Type":"session_meta"`, 1), false},
		{"unknown envelope field", strings.Replace(validSessionMeta, `"ordinal":0`, `"ordinal":0,"unexpected":true`, 1), false},
		{"trailing JSON", strings.TrimSpace(validSessionMeta) + " {}\n", false},
		{"no newline", strings.TrimSpace(validSessionMeta), false},
		{"oversized first line", strings.Repeat(" ", sessionMetaLimit) + validSessionMeta, false},
		{"version injection", strings.Replace(validSessionMeta, "0.166.0", `0.166.0\nattack`, 1), false},
		{"invalid UTF8", strings.Replace(validSessionMeta, "codex-tui", string([]byte{0xff}), 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version, err := decodeSessionCodexVersion(strings.NewReader(tc.line))
			if tc.valid && (err != nil || version != "0.166.0") || !tc.valid && (err == nil || version != "") {
				t.Fatalf("version=%q err=%v", version, err)
			}
		})
	}
	// The reader itself, rather than only the parser's output, is bounded.
	first := bytes.NewReader([]byte(validSessionMeta + "unread tail"))
	if _, err := decodeSessionCodexVersion(first); err != nil || first.Len() != len("unread tail") {
		t.Fatalf("read beyond first newline: remaining=%d err=%v", first.Len(), err)
	}
	r := bytes.NewReader([]byte(strings.Repeat("x", sessionMetaLimit*2)))
	if _, err := decodeSessionCodexVersion(r); err == nil || r.Len() != sessionMetaLimit {
		t.Fatalf("unbounded read: remaining=%d err=%v", r.Len(), err)
	}
	// A valid line ending at the exact cap is accepted without reading a tail.
	line := strings.TrimSuffix(validSessionMeta, "\n")
	line += strings.Repeat(" ", sessionMetaLimit-len(line)-1) + "\n"
	r = bytes.NewReader([]byte(line + "tail"))
	if version, err := decodeSessionCodexVersion(r); err != nil || version != "0.166.0" || r.Len() != 4 {
		t.Fatalf("cap boundary: version=%q remaining=%d err=%v", version, r.Len(), err)
	}
}

func TestSessionCodexVersionPathBoundary(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "codex")
	path := filepath.Join(home, "sessions", "rollout.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(validSessionMeta), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", home)
	if version, err := readSessionCodexVersion(path); err != nil || version != "0.166.0" {
		t.Fatalf("regular rollout: %q %v", version, err)
	}
	link := filepath.Join(home, "sessions", "link.jsonl")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside.jsonl")
	if err := os.WriteFile(outside, []byte(validSessionMeta), 0600); err != nil {
		t.Fatal(err)
	}
	escape := filepath.Join(home, "sessions", "escape")
	if err := os.Symlink(base, escape); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"", "relative.jsonl", path + "\n", outside, link, filepath.Dir(path), filepath.Join(escape, "outside.jsonl"), filepath.Join(home, "version.json"), home + "/sessions/../version.json"} {
		if version, err := readSessionCodexVersion(input); err == nil || version != "" {
			t.Fatalf("unsafe path %q: %q %v", input, version, err)
		}
	}
	// Missing CODEX_HOME uses the redirected user home, never an update cache.
	t.Setenv("HOME", base)
	t.Setenv("CODEX_HOME", "")
	if err := os.Rename(home, filepath.Join(base, ".codex")); err != nil {
		t.Fatal(err)
	}
	if version, err := readSessionCodexVersion(filepath.Join(base, ".codex/sessions/rollout.jsonl")); err != nil || version != "0.166.0" {
		t.Fatalf("default home: %q %v", version, err)
	}
}
