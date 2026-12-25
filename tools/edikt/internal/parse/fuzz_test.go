package parse

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzFrontmatter exercises untrusted Markdown + YAML frontmatter parsing.
// Invariant: arbitrary inputs never panic and StripFrontmatter never exceeds
// the normalized input length.
func FuzzFrontmatter(f *testing.F) {
	entries, err := os.ReadDir(filepath.Join("testdata", "regressions"))
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if raw, readErr := os.ReadFile(filepath.Join("testdata", "regressions", e.Name())); readErr == nil {
				f.Add(string(raw))
			}
		}
	}
	f.Add("---\nid: ADR-901\nstatus: accepted\n---\n# Body\n")
	f.Add("# No frontmatter\n**Status:** Active\n")

	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 64*1024 {
			return
		}
		norm := normalizeLineEndings(input)
		stripped := StripFrontmatter(norm)
		if len(stripped) > len(norm) {
			t.Fatalf("StripFrontmatter grew input: %d > %d", len(stripped), len(norm))
		}
		_, _ = parseFrontmatter(norm)
		_ = extractBoldStatus(norm)
	})
}

// TestFrontmatterParserRegressions replays every committed fixture under
// testdata/regressions/ deterministically on C1 `go test` (RULE-0005).
func TestFrontmatterParserRegressions(t *testing.T) {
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
			norm := normalizeLineEndings(string(raw))
			stripped := StripFrontmatter(norm)
			if len(stripped) > len(norm) {
				t.Fatalf("StripFrontmatter grew input: %d > %d", len(stripped), len(norm))
			}
			fm, fmErr := parseFrontmatter(norm)
			bold := extractBoldStatus(norm)

			switch e.Name() {
			case "empty.md":
				if fmErr != nil || fm != (Frontmatter{}) {
					t.Fatalf("empty.md: parseFrontmatter=(%+v, %v), want zero Frontmatter and nil err", fm, fmErr)
				}
				if stripped != norm {
					t.Fatalf("empty.md: StripFrontmatter=%q, want %q", stripped, norm)
				}
				if bold != "" {
					t.Fatalf("empty.md: extractBoldStatus=%q, want empty", bold)
				}
			case "unclosed-frontmatter.md":
				if fmErr != nil || fm != (Frontmatter{}) {
					t.Fatalf("unclosed-frontmatter.md: parseFrontmatter=(%+v, %v), want zero Frontmatter and nil err", fm, fmErr)
				}
				if stripped != norm {
					t.Fatalf("unclosed-frontmatter.md: StripFrontmatter modified unclosed frontmatter: got %q, want %q", stripped, norm)
				}
			case "malformed-yaml-frontmatter.md":
				if fmErr == nil {
					t.Fatalf("malformed-yaml-frontmatter.md: expected YAML parse error, got nil")
				}
				wantStripped := "# Malformed YAML header\n**Status:** Accepted\n"
				if stripped != wantStripped {
					t.Fatalf("malformed-yaml-frontmatter.md: StripFrontmatter=%q, want %q", stripped, wantStripped)
				}
				if bold != "Accepted" {
					t.Fatalf("malformed-yaml-frontmatter.md: extractBoldStatus=%q, want Accepted", bold)
				}
			}
		})
	}
}
