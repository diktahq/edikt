package cmd

// doctor_manifest_drift.go — the detection half of upgrade-manifest reconciliation.
//
// `edikt upgrade` reconciles each managed surface against the PROJECT'S current
// contents rather than the VERSION'S manifest, so two of the three directions
// are unreachable from its loops:
//
//	present + stale      -> update    works everywhere
//	declared + absent    -> install   agents and rule packs iterate installed
//	                                  files, so an artifact the project lacks is
//	                                  never visited and never reported
//	present + retired    -> remove    hooks implement it; the guard requires the
//	                                  retired script's FILE to be gone, and
//	                                  nothing ever deletes retired hook scripts
//
// Measured on a real 0.8.0 upgrade: five agents declared `always:` were absent
// afterwards, including sidecar-extractor, which 14 command files dispatch and
// whose absence makes that dispatch resolve to nothing with no error. All five
// are Task-dispatched via subagent_type:, which resolves only from
// .claude/agents/ — which is why `always:` presence is the right subject set
// and evaluator-headless (install-root resolved, never Task-dispatched) is
// correctly not in it.
//
// WHY THIS IS NOT PART OF UPGRADE. A drift check that only runs during an
// upgrade cannot tell you that your LAST upgrade was incomplete — which is
// exactly the state a user is in when this fires. It reads the manifests and
// the project directly.
//
// Every measured surface carries its declaration count as the denominator. "0 missing" is
// only meaningful beside "of 9 declared"; without it, a surface that was never
// examined is indistinguishable from one that is complete.
//
// NOT A DUPLICATE OF checkAgentDrift. That check walks templates and compares
// CONTENT of copies that exist; its doc says outright "Missing copies are fine
// — project installs are optional and per-repo", and it skips a missing file.
// That is true for stack-conditional agents and false for the `always:` list,
// whose members tier-1 commands dispatch by name and whose absence makes the
// dispatch resolve to nothing. This check covers PRESENCE against `always:`
// only; content drift remains checkAgentDrift's.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"gopkg.in/yaml.v3"
)

// surfaceDrift is one managed surface's reconciliation state.
type surfaceDrift struct {
	Name         string
	Declared     int      // declaration count — the denominator
	Missing      []string // declared and available (shipped or overridden), absent from the project
	Unknown      []string // declared, neither shipped nor provided by a project override
	Retired      []string // present in the project, no longer shipped
	NotInspected []string // individual files whose ownership could not be read, with reasons
	Inspected    bool     // false when the declaration could not be read
	Reason       string   // why not inspected
	OptedOut     bool     // surface is optional and this project declares none of it
}

// declaredAgents reads the agent registry's `always:` list — the agents every
// project gets regardless of stack. Stack-conditional entries are deliberately
// excluded: whether a project should have the Go agent depends on the project,
// but `always:` is unconditional and is what a version guarantees.
func declaredAgents(templatesRoot string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(templatesRoot, "agents", "_registry.yaml"))
	if err != nil {
		return nil, err
	}
	var reg map[string][]string
	if err := yaml.Unmarshal(b, &reg); err != nil {
		return nil, err
	}
	out := append([]string(nil), reg["always"]...)
	sort.Strings(out)
	return out, nil
}

// Match the pack-name allowlist in commands/upgrade.md before resolving paths.
var rulePackName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// declaredRulePacks reads the project's configured pack names.
func declaredRulePacks(projectRoot string) ([]string, error) {
	// LoadConfig supplies defaults for a missing file. This check must measure
	// the project's declaration, so absence is unmeasured rather than opt-out.
	if _, err := os.Stat(filepath.Join(projectRoot, ".edikt", "config.yaml")); err != nil {
		return nil, fmt.Errorf(".edikt/config.yaml unreadable: %w", err)
	}
	cfg, err := govrun.LoadConfig(projectRoot)
	if err != nil {
		return nil, fmt.Errorf(".edikt/config.yaml unreadable or invalid: %w", err)
	}
	rulesNode := &cfg.Rules
	for rulesNode.Kind == yaml.AliasNode && rulesNode.Alias != nil {
		rulesNode = rulesNode.Alias
	}
	if rulesNode.Kind == 0 || rulesNode.Tag == "!!null" {
		return nil, nil // Absent or null rules: this project opts out.
	}
	if rulesNode.Kind != yaml.MappingNode {
		shape := "scalar"
		switch rulesNode.Kind {
		case yaml.SequenceNode:
			shape = "sequence"
		case yaml.AliasNode:
			shape = "alias"
		}
		found, err := yaml.Marshal(rulesNode)
		if err != nil {
			return nil, fmt.Errorf("rules: expected a mapping, found %s (%q)", shape, rulesNode.Value)
		}
		// Quote YAML so block sequences and multiline scalars stay on one line.
		return nil, fmt.Errorf("rules: expected a mapping, found %s (%q)", shape, strings.TrimSpace(string(found)))
	}
	var rules map[string]yaml.Node
	if err := rulesNode.Decode(&rules); err != nil {
		return nil, fmt.Errorf("rules: invalid mapping: %w", err)
	}
	var out []string
	for name := range rules {
		if !rulePackName.MatchString(name) {
			return nil, fmt.Errorf("rules: invalid pack name %q", name)
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// installedStems lists the base names of *.md files in dir, extension stripped.
// A missing directory yields an empty set and no error: a project that never
// installed a surface has zero of it, which is a real measurement, not a
// failure to measure.
func installedStems(dir string) (map[string]bool, error) {
	out := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		out[strings.TrimSuffix(e.Name(), ".md")] = true
	}
	return out, nil
}

// agentManifestDrift reconciles declared agents against installed copies.
//
// Undeclared project artifacts are only reported when no template ships for
// them. A user's own agent is not a retired one, and ownership must be provable
// before anything is called edikt's.
func agentManifestDrift(projectRoot, templatesRoot string, declared []string, installed map[string]bool) surfaceDrift {
	d := surfaceDrift{Name: "agents", Declared: len(declared), Inspected: true}
	declaredSet := map[string]bool{}
	for _, s := range declared {
		declaredSet[s] = true
		if !installed[s] {
			d.Missing = append(d.Missing, s)
		}
	}
	sort.Strings(d.Missing)
	var candidates []string
	for s := range installed {
		if declaredSet[s] {
			continue
		}
		if _, err := os.Stat(filepath.Join(templatesRoot, "agents", s+".md")); err == nil {
			continue
		}
		candidates = append(candidates, s)
	}
	if len(candidates) == 0 {
		return d
	}

	// Match upgrade's customization exclusions before checking provenance.
	var cfg struct {
		Agents struct {
			Custom []string `yaml:"custom"`
		} `yaml:"agents"`
	}
	config, err := os.ReadFile(filepath.Join(projectRoot, ".edikt", "config.yaml"))
	if err == nil {
		err = yaml.Unmarshal(config, &cfg)
	}
	if err != nil && !os.IsNotExist(err) {
		d.NotInspected = append(d.NotInspected, fmt.Sprintf(".edikt/config.yaml (cannot inspect agent customizations: %s)", err))
		return d
	}
	custom := make(map[string]bool, len(cfg.Agents.Custom))
	for _, slug := range cfg.Agents.Custom {
		custom[slug] = true
	}
	for _, s := range candidates {
		if custom[s] {
			continue
		}
		body, err := os.ReadFile(filepath.Join(projectRoot, ".claude", "agents", s+".md"))
		if err != nil {
			d.NotInspected = append(d.NotInspected, fmt.Sprintf(".claude/agents/%s.md (cannot inspect ownership: %s)", s, err))
			continue
		}
		if strings.Contains(string(body), "<!-- edikt:custom -->") {
			continue
		}
		if frontmatterValue(body, "edikt_template_version") != "" || frontmatterValue(body, "edikt_template_hash") != "" || strings.Contains(string(body), "<!-- edikt:generated -->") {
			d.Retired = append(d.Retired, s)
		}
	}
	sort.Strings(d.Retired)
	sort.Strings(d.NotInspected)
	return d
}

// rulePackDrift shares .claude/rules with user files and compiler output.
// Only the generated marker used by upgrade/rules-update proves pack ownership.
func rulePackDrift(projectRoot, templatesRoot string, declared []string, installed map[string]bool) surfaceDrift {
	shipped := func(name string) bool {
		for _, tier := range []string{"base", "lang", "framework"} {
			if info, err := os.Stat(filepath.Join(templatesRoot, "rules", tier, name+".md")); err == nil && info.Mode().IsRegular() {
				return true
			}
		}
		return false
	}
	overridden := func(name string) bool {
		// Match init's lookup order: current overrides win; the legacy
		// location remains supported until the user moves the file.
		for _, dir := range []string{"rules", "templates"} {
			if info, err := os.Stat(filepath.Join(projectRoot, ".edikt", dir, name+".md")); err == nil && info.Mode().IsRegular() {
				return true
			}
		}
		return false
	}
	d := surfaceDrift{Name: "rule packs", Declared: len(declared), Inspected: true}
	declaredSet := make(map[string]bool, len(declared))
	for _, name := range declared {
		declaredSet[name] = true
		switch {
		case !shipped(name) && !overridden(name):
			d.Unknown = append(d.Unknown, name)
		case !installed[name]:
			d.Missing = append(d.Missing, name)
		}
	}
	for name := range installed {
		// Declared packs were classified above; only undeclared packs retire.
		if declaredSet[name] {
			continue
		}
		// Compiled governance, gov:sync's linter-* output (which also uses
		// edikt:generated), and project overrides are not template packs.
		if name == "governance" || strings.HasPrefix(name, "linter-") || shipped(name) || overridden(name) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(projectRoot, ".claude", "rules", name+".md"))
		if err != nil {
			d.NotInspected = append(d.NotInspected, fmt.Sprintf(".claude/rules/%s.md (cannot inspect ownership: %s)", name, err))
			continue
		}
		if strings.Contains(string(content), "<!-- edikt:generated -->") {
			d.Retired = append(d.Retired, name)
		}
	}
	sort.Strings(d.Missing)
	sort.Strings(d.Unknown)
	sort.Strings(d.Retired)
	sort.Strings(d.NotInspected)
	d.OptedOut = len(declared) == 0 && len(d.Retired) == 0 && len(d.NotInspected) == 0
	return d
}

// runManifestDriftCheck reports per-surface reconciliation drift. Returns
// (warnings, ran).
func runManifestDriftCheck(projectRoot, templatesRoot string, w io.Writer) (warns int, ran bool) {
	if templatesRoot == "" {
		return 0, false
	}
	if _, err := os.Stat(templatesRoot); err != nil {
		return 0, false
	}

	var surfaces []surfaceDrift

	if declared, err := declaredAgents(templatesRoot); err != nil {
		surfaces = append(surfaces, surfaceDrift{Name: "agents", Reason: "agent registry unreadable: " + err.Error()})
	} else {
		installed, ierr := installedStems(filepath.Join(projectRoot, ".claude", "agents"))
		if ierr != nil {
			surfaces = append(surfaces, surfaceDrift{Name: "agents", Reason: ".claude/agents unreadable"})
		} else {
			surfaces = append(surfaces, agentManifestDrift(projectRoot, templatesRoot, declared, installed))
		}
	}

	if declared, err := declaredRulePacks(projectRoot); err != nil {
		surfaces = append(surfaces, surfaceDrift{Name: "rule packs", Reason: err.Error()})
	} else {
		installed, ierr := installedStems(filepath.Join(projectRoot, ".claude", "rules"))
		if ierr != nil {
			surfaces = append(surfaces, surfaceDrift{Name: "rule packs", Reason: ".claude/rules unreadable"})
		} else {
			d := rulePackDrift(projectRoot, templatesRoot, declared, installed)
			surfaces = append(surfaces, d)
		}
	}

	if len(surfaces) == 0 {
		return 0, false
	}

	fmt.Fprintln(w, "  ── Upgrade Manifest Drift ─────────────────────")

	missingArtifacts := false
	missingAgents := false
	for _, s := range surfaces {
		if !s.Inspected {
			// A surface that could not be read was not measured, and must
			// never be folded into a clean result.
			fmt.Fprintf(w, "  WARN: %s — UNMEASURED (%s)\n", s.Name, s.Reason)
			warns++
			continue
		}
		if s.OptedOut {
			fmt.Fprintf(w, "  OK: %s — no packs declared in .edikt/config.yaml; this project opts out\n", s.Name)
			continue
		}
		if len(s.Missing) == 0 && len(s.Retired) == 0 && len(s.Unknown) == 0 && len(s.NotInspected) == 0 {
			if s.Name == "agents" {
				fmt.Fprintf(w, "  OK: agents — %d of %d always-installed agents this version declares are present, none retired\n", s.Declared, s.Declared)
			} else {
				fmt.Fprintf(w, "  OK: %s — %d of %d declared present, none retired\n", s.Name, s.Declared, s.Declared)
			}
			continue
		}
		for _, file := range s.NotInspected {
			fmt.Fprintf(w, "  WARN: %s — not inspected: %s\n", s.Name, file)
			fmt.Fprintln(w, "      fix the file or symlink so it is readable, then re-run edikt doctor")
			warns++
		}
		if len(s.Missing) > 0 {
			missingArtifacts = true
			missingAgents = missingAgents || s.Name == "agents"
			declaration := "by this version"
			if s.Name == "rule packs" {
				declaration = "in .edikt/config.yaml"
			}
			fmt.Fprintf(w, "  WARN: %s — %d of %d declared %s are NOT installed:\n", s.Name, len(s.Missing), s.Declared, declaration)
			for _, m := range s.Missing {
				fmt.Fprintf(w, "      missing: %s\n", m)
			}
			if s.Name == "rule packs" {
				fmt.Fprintln(w, "      run /edikt:upgrade to install them")
			}
			warns += len(s.Missing)
		}
		if len(s.Unknown) > 0 {
			fmt.Fprintf(w, "  WARN: %s — %d of %d declared unknown to this version:\n", s.Name, len(s.Unknown), s.Declared)
			for _, name := range s.Unknown {
				fmt.Fprintf(w, "      unknown: %s\n", name)
			}
			fmt.Fprintln(w, "      remove from `rules:` or add an override at .edikt/rules/<name>.md")
			warns += len(s.Unknown)
		}
		if len(s.Retired) > 0 {
			fmt.Fprintf(w, "  WARN: %s — %d installed that this version no longer ships:\n", s.Name, len(s.Retired))
			for _, r := range s.Retired {
				fmt.Fprintf(w, "      retired: %s\n", r)
			}
			if s.Name == "rule packs" {
				fmt.Fprintln(w, "      this is edikt's old pack; delete the file, or remove the <!-- edikt:generated --> marker to keep it as your own")
			} else {
				fmt.Fprintln(w, "      review retired agent files and delete those you no longer need")
			}
			warns += len(s.Retired)
		}
	}

	if missingArtifacts {
		fmt.Fprintln(w, "    Run /edikt:upgrade: it installs what this version or your config declares")
		fmt.Fprintln(w, "    and the project lacks, and lists each one before it asks to proceed.")
		if missingAgents {
			fmt.Fprintln(w, "    A missing agent makes its dispatch resolve to nothing, with no error.")
		}
	}
	return warns, true
}
