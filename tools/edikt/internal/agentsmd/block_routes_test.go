package agentsmd_test

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func ambientCore(t *testing.T, root string) phaseb.AmbientCore {
	t.Helper()
	pairs, err := sidecar.Discover(root, []string{"docs/architecture/decisions", "docs/architecture/invariants", "docs/guidelines"})
	if err != nil {
		t.Fatal(err)
	}
	var active []sidecar.Pair
	for _, p := range pairs {
		excluded, _ := sidecar.StatusExcluded(p.Kind, p.ParentPath)
		if !p.Skip && !excluded {
			active = append(active, p)
		}
	}
	return phaseb.CollectAmbientCore(active)
}

func TestBlockOmitsRetiredRegister(t *testing.T) {
	for _, count := range []int{0, 2} {
		t.Run(fmt.Sprintf("lines-%d", count), func(t *testing.T) {
			root := fixture(t)
			for i := count; i > 0; i-- {
				write(t, root, fmt.Sprintf("docs/architecture/decisions/ADR-%03d-retired.md", i),
					fmt.Sprintf("---\nstatus: superseded\nsuperseded_by: ADR-%03d\n---\n# Retired decision\n", i+10))
			}
			block := compiled(t, root)
			core := read(t, root, ".claude/rules/governance.md")
			for _, body := range []string{block, core} {
				if strings.Contains(body, "Retired Register") || strings.Contains(body, "superseded by") || strings.Contains(body, "Rejected by") {
					t.Fatalf("register reached ambient surface: %s", body)
				}
			}
			if count > 0 {
				register, err := phaseb.ReadCompiledRegister(root + "/.claude/rules/governance/retired.md")
				if err != nil {
					t.Fatal(err)
				}
				if got := len(regexp.MustCompile(`(?m)^- .*$`).FindAllString(register, -1)); got != count {
					t.Fatalf("scoped register has %d pointers, want %d", got, count)
				}
			}
		})
	}
}

func addRouteRecord(t *testing.T, root, id, paths string) {
	t.Helper()
	name := id + "-route"
	write(t, root, "docs/architecture/decisions/"+name+".md",
		"---\nstatus: accepted\n---\n# Route decision\n\n## Decision\n\nKeep the route visible.\n")
	write(t, root, "docs/architecture/decisions/"+name+".edikt.yaml", fmt.Sprintf(
		"schema_version: 2\ntopic: routing\npath: docs/architecture/decisions/%s.md\n%s"+
			"signals: [route]\ndirectives:\n  - text: %q\n"+
			"    source_excerpts:\n      - line_start: 8\n        line_end: 8\n        quote: Keep the route visible.\n", name, paths, "Keep the route visible. (ref: "+id+")"))
}

func TestBlockSkillRouteLine(t *testing.T) {
	const bullet = "- A topic whose core route names a skill path (`.claude/skills/<topic>/SKILL.md`) has no rules file: read that skill before work on that topic."
	for _, tc := range []struct {
		name       string
		paths      []string
		wantBullet bool
	}{
		{"no routes", nil, false},
		{"file backed with skill stub", []string{"paths: [src/**]\n"}, false},
		{"skill only", []string{""}, true},
		{"mixed topic", []string{"paths: [src/**]\n", ""}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			for i, paths := range tc.paths {
				addRouteRecord(t, root, fmt.Sprintf("ADR-%03d", i+1), paths)
			}
			block := compiled(t, root)
			core := read(t, root, ".claude/rules/governance.md")
			coreHasRoute := strings.Contains(core, "this topic has no rules file.")
			if coreHasRoute != tc.wantBullet {
				t.Fatalf("fixture skill-only route=%t, want %t:\n%s", coreHasRoute, tc.wantBullet, core)
			}
			var wantRoutes []string
			if tc.wantBullet {
				wantRoutes = []string{".claude/skills/edikt-routing/SKILL.md"}
			}
			if got := ambientCore(t, root).SkillOnlyRoutes; !reflect.DeepEqual(got, wantRoutes) {
				t.Errorf("shared skill-only routes=%q, want %q", got, wantRoutes)
			}
			if got := strings.Count(block, bullet); got != boolCount(tc.wantBullet) {
				t.Errorf("skill-route bullet count=%d, want %d:\n%s", got, boolCount(tc.wantBullet), block)
			}
			own, _, _ := strings.Cut(block, "### Invariants")
			if regexp.MustCompile(`/edikt:[a-z]`).MatchString(own) {
				t.Error("block's own text names a slash command")
			}
			if tc.wantBullet {
				if !strings.Contains(own, bullet) {
					t.Error("skill-route bullet must be in How to work here")
				}
				read(t, root, ".claude/skills/edikt-routing/SKILL.md")
			}
		})
	}
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestBlockHooksConfigAndFreshness(t *testing.T) {
	root := fixture(t)
	const signal = "line starting `edikt: `"
	for _, settings := range []struct {
		name, config string
		enabled      bool
	}{
		{"absent", "platforms: [claude, codex]\n", false},
		{"enabled", "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: true\n", true},
		{"disabled", "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: false\n", false},
	} {
		t.Run(settings.name, func(t *testing.T) {
			write(t, root, ".edikt/config.yaml", settings.config)
			if settings.name != "absent" {
				enabled, drifts, err := govrun.CompareCodexOutputs(root)
				if err != nil || !enabled {
					t.Fatalf("compare: enabled=%t, err=%v", enabled, err)
				}
				found := false
				for _, drift := range drifts {
					if drift.Path == "AGENTS.md" {
						found = true
					}
				}
				if !found {
					t.Fatal("changing hooks setting did not report stale AGENTS.md")
				}
				if _, err := compile(root, true); err == nil {
					t.Fatal("check accepted stale hooks sentence")
				}
			}
			block := compiled(t, root)
			own, _, _ := strings.Cut(block, "### Invariants")
			if regexp.MustCompile(`\b(?:Codex|Claude Code)\b`).MatchString(own) {
				t.Fatalf("block addresses a specific product's agent:\n%s", own)
			}
			if strings.Contains(block, signal) != settings.enabled {
				t.Fatalf("hooks enabled=%t, block:\n%s", settings.enabled, block)
			}
			if _, err := compile(root, true); err != nil {
				t.Fatalf("fresh check: %v", err)
			}
			_, drifts, err := govrun.CompareCodexOutputs(root)
			if err != nil || len(drifts) != 0 {
				t.Fatalf("fresh compare: drifts=%v, err=%v", drifts, err)
			}
		})
	}
}
