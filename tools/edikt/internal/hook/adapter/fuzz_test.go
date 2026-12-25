package adapter

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// FuzzAdapterParse exercises the host hook JSON stdin parser against arbitrary
// untrusted wire bytes. Invariant: Parse must never panic; on success,
// Absent() is true iff trimmed input is empty and PayloadDigest is non-empty.
func FuzzAdapterParse(f *testing.F) {
	entries, err := os.ReadDir(filepath.Join("testdata", "regressions"))
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if raw, readErr := os.ReadFile(filepath.Join("testdata", "regressions", e.Name())); readErr == nil {
				f.Add(raw)
			}
		}
	}
	f.Add([]byte(`{"hook_event_name":"PreToolUse","tool_name":"Edit","tool_input":{"file_path":"a.go"}}`))
	f.Add([]byte(`{}`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 64*1024 {
			return
		}
		p, err := Parse(raw)
		if err != nil {
			return
		}
		wantAbsent := len(bytes.TrimSpace(raw)) == 0
		if p.Absent() != wantAbsent {
			t.Fatalf("Absent()=%v, want %v for raw=%q", p.Absent(), wantAbsent, string(raw))
		}
		if d := p.PayloadDigest("fuzz"); d == "" {
			t.Fatal("PayloadDigest returned empty string")
		}
	})
}

// TestAdapterParseRegressions replays every committed adversarial/crash hook
// payload under testdata/regressions/ deterministically at C1 (RULE-0005).
func TestAdapterParseRegressions(t *testing.T) {
	dir := filepath.Join("testdata", "regressions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read regression fixtures %s: %v", dir, err)
	}
	if len(entries) == 0 {
		t.Fatalf("no regression fixtures found in %s", dir)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			raw, readErr := os.ReadFile(filepath.Join(dir, e.Name()))
			if readErr != nil {
				t.Fatalf("read fixture: %v", readErr)
			}
			p, err := Parse(raw)
			switch e.Name() {
			case "whitespace-only.json":
				if err != nil {
					t.Fatalf("whitespace-only.json: unexpected error: %v", err)
				}
				if !p.Absent() {
					t.Fatalf("whitespace-only.json: expected Absent()=true, got false")
				}
			case "nonstring-tool-input.json":
				if err != nil {
					t.Fatalf("nonstring-tool-input.json: unexpected error: %v", err)
				}
				if p.Absent() {
					t.Fatalf("nonstring-tool-input.json: expected Absent()=false")
				}
				if p.Event != "PreToolUse" {
					t.Fatalf("nonstring-tool-input.json: Event=%q, want PreToolUse", p.Event)
				}
				if d := p.PayloadDigest("regression"); d == "" {
					t.Fatalf("nonstring-tool-input.json: expected non-empty PayloadDigest")
				}
			case "truncated.json":
				if err == nil {
					t.Fatalf("truncated.json: expected parse error, got nil")
				}
			default:
				if err == nil {
					wantAbsent := len(bytes.TrimSpace(raw)) == 0
					if p.Absent() != wantAbsent {
						t.Fatalf("%s: Absent()=%v, want %v", e.Name(), p.Absent(), wantAbsent)
					}
					if d := p.PayloadDigest("regression"); d == "" {
						t.Fatalf("%s: empty PayloadDigest", e.Name())
					}
				}
			}
		})
	}
}
