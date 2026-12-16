// Package protectedset defines the managed path scope shared by write guards.
package protectedset

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"golang.org/x/text/unicode/norm"
)

// Definition is immutable. Both guards use Default, with the legacy guard
// retaining its byte-range checks after this shared scope lookup.
type Definition struct{}

var Default = &Definition{}

func (d *Definition) InScope(path string) bool        { return InScope(path) }
func (d *Definition) WhollyCompiled(path string) bool { return WhollyCompiled(path) }
func (d *Definition) GeneratedBasename(base string) bool {
	switch ScopeKey(base) {
	case "manifest.yaml", "delivery-map.yaml", adapter.SkillFileKey:
		return true
	}
	return false
}

func (d *Definition) GeneratedPath(real string) bool {
	return d.GeneratedBasename(filepath.Base(real)) ||
		(ScopeKey(filepath.Base(real)) == "topics.yaml" && strings.Contains(real, string(filepath.Separator)+".edikt"+string(filepath.Separator)))
}

// legacyResolve retains the existing guard's resolution behavior.
func legacyResolve(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			return resolved
		}
		return abs
	}
	return p
}

func ScopeKey(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(strings.TrimSpace(b.String()))
}

func WhollyCompiled(real string) bool {
	sep := string(os.PathSeparator)
	rulesDir := sep + filepath.FromSlash(adapter.GovernanceRulesSegment)
	if strings.Contains(real, rulesDir) {
		return true
	}
	if ScopeKey(filepath.Base(real)) == "governance.md" &&
		strings.Contains(real, sep+adapter.HostConfigSegment+sep+"rules"+sep) {
		return true
	}
	if strings.Contains(real, sep+filepath.FromSlash(adapter.SkillsSegmentPrefix)) {
		return true
	}
	return false
}

func InScope(fp string) bool {
	cwd, _ := os.Getwd()
	return inScopeResolved(legacyResolve(fp), cwd, legacyResolve)
}

func inScopeResolved(real, cwd string, resolve func(string) string) bool {
	base := filepath.Base(real)
	sep := string(os.PathSeparator)

	key := ScopeKey(base)
	if key == adapter.InstructionFileKey || key == adapter.AgentsInstructionFileKey {
		return true
	}

	if key == adapter.SettingsFileKey {
		hostHome := os.Getenv(adapter.HostHomeEnv)
		if hostHome == "" {
			if home, err := os.UserHomeDir(); err == nil {
				hostHome = filepath.Join(home, adapter.HostHomeDirName)
			}
		}
		if hostHome != "" {
			chReal := resolve(hostHome)
			if real == chReal || strings.HasPrefix(real, chReal+sep) {
				return true
			}
		}
		return strings.Contains(real, sep+adapter.HostConfigSegment+sep)
	}

	if strings.HasSuffix(key, ".md") {
		if strings.Contains(real, sep+adapter.HostConfigSegment+sep+"rules"+sep) &&
			(strings.Contains(real, sep+"governance"+sep) || key == "governance.md") {
			return true
		}
	}

	rulesMarker := sep + filepath.FromSlash(adapter.GovernanceRulesSegment)
	if (key == "manifest.yaml" || key == "delivery-map.yaml") && strings.Contains(real, rulesMarker) {
		return true
	}
	if key == "topics.yaml" && strings.Contains(real, sep+".edikt"+sep) {
		return true
	}
	if key == adapter.SkillFileKey && strings.Contains(real, sep+filepath.FromSlash(adapter.SkillsSegmentPrefix)) {
		return true
	}

	if cwd == "" {
		return false
	}
	for _, rel := range GovernanceDirs() {
		cand := resolve(filepath.Join(cwd, rel))
		if cand != "" && (real == cand || strings.HasPrefix(real, cand+sep)) {
			return true
		}
	}
	return false
}

func GovernanceDirs() []string {
	return []string{
		filepath.Join("docs", "architecture", "decisions"),
		filepath.Join("docs", "architecture", "invariants"),
		filepath.Join("docs", "guidelines"),
	}
}
