package hook

// postcompact.go — the Go replacement for templates/hooks/post-compact.sh
// (PLAN-v080-reliability-core Phase 12). Re-injects the active plan phase and
// invariants after context compaction.
//
// NOT EXERCISED BY test/fixtures/hook-corpus/post-compact/matrix.yaml, BUT
// STILL IMPLEMENTED HERE: the plan-phase-table branch (planPhaseRow,
// EVAL_STATE parsing, "Context Needed" extraction). The base fixture tree's
// docs/plans/ is empty by design (see _base/README.md), so PLAN_DIR is never
// a real directory in any recorded scenario — see matrix.yaml's own header
// comment for why inventing a phase-table fixture was judged not worth the
// risk of encoding an unverified table convention as gate-tested truth. The
// invariants branch (the OTHER half of this hook's job) IS exercised, via
// _base/project/docs/architecture/invariants/'s one fixture file.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/parse"
	"github.com/diktahq/edikt/tools/edikt/internal/projectroot"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func init() {
	Register("post-compact", postCompact)
	Register("session-compact", sessionCompact)
}

// postCompact is deliberately QUIET.
//
// PostCompact is not a hookSpecificOutput event (adapter/hookevents.go): the
// host's reply union — read from the 2.1.257 binary on 2026-09-02 — does not
// include it, so the additionalContext this handler used to emit was a
// visible hook error since 2.1.248 and a silent discard before. It never
// reached the model. The context now travels on SessionStart, which the host
// fires with source "compact" after every compaction and which IS a member;
// see sessionCompact. This handler stays registered so the event's firing is
// journaled like every other, and replies with nothing — a top-level
// systemMessage is the MOST it may ever carry, and it has nothing operator-
// facing to say.
func postCompact(*Invocation) Result {
	return Result{}
}

// sessionCompact re-injects the active plan phase and invariants after a
// context compaction. It fires on SessionStart (settings.json.tmpl registers
// it under matcher "compact") and reads `source` from the payload rather
// than trusting the matcher alone: a settings file edited to drop the
// matcher would otherwise re-inject on every startup, resume and clear.
func sessionCompact(inv *Invocation) Result {
	if inv.Payload.Source != "compact" {
		return Result{}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return Result{}
	}
	root, ok := projectroot.Find(cwd)
	if !ok {
		return Result{}
	}
	configPath := filepath.Join(root, ".edikt", "config.yaml")
	configBytes, err := os.ReadFile(configPath) //nolint:gosec // project-local config
	if err != nil {
		return Result{}
	}

	base := configBase(configBytes)
	planDir := configPlanDir(configBytes, base)
	planMsg := postCompactPlanMessage(root, planDir)
	invMsg := postCompactInvariantsMessage(root, base)
	if planMsg == "" && invMsg == "" {
		return Result{}
	}

	msg := "Context recovered after compaction."
	if planMsg != "" {
		msg += " " + planMsg
	}
	if invMsg != "" {
		msg += " " + invMsg
	}
	return Result{Response: adapter.Response{Context: msg}}
}

func postCompactPlanMessage(root, planDir string) string {
	// Look up relative plans under the project root even when the process
	// runs in a subdirectory. Print the original root-relative spelling to
	// preserve the shell hook's message bytes at the root.
	lookupDir := planDir
	if !filepath.IsAbs(lookupDir) {
		lookupDir = filepath.Join(root, lookupDir)
	}
	planPath := mostRecentPlanFile(lookupDir)
	if planPath == "" {
		return ""
	}
	body, err := os.ReadFile(planPath) //nolint:gosec // project-local plan file
	if err != nil {
		return ""
	}
	fields, ok := planPhaseRow(body)
	if !ok {
		return ""
	}
	phaseNum := phaseNumDigits(phaseField(fields, 2))
	phaseTheme := phaseField(fields, 3)
	planName := planNameFromHeading(body)
	attempt := phaseField(fields, 4)
	if !attemptFormatRe.MatchString(attempt) {
		attempt = ""
	}

	evalState := filepath.Join(root, ".edikt", "state", "plan-eval", strings.TrimSuffix(filepath.Base(planPath), ".md")+"-eval.json")
	failMsg := postCompactFailMessage(evalState)
	contextMsg := postCompactContextMessage(body, phaseNum)

	msg := fmt.Sprintf("Active plan: %s. Phase %s", planName, phaseNum)
	if phaseTheme != "" {
		msg += " — " + phaseTheme
	}
	if attempt != "" {
		msg += fmt.Sprintf(" (attempt %s)", attempt)
	}
	msg += "."
	if failMsg != "" {
		msg += " " + failMsg + "."
	}
	if contextMsg != "" {
		msg += " " + contextMsg
	}
	msg += fmt.Sprintf(" Re-read %s for full phase details.", filepath.Join(planDir, filepath.Base(planPath)))
	return msg
}

// postCompactFailMessage mirrors the EVAL_STATE python heredoc: collect
// every criterion with status "fail" across every phase, and the FIRST
// non-empty fail_reason encountered.
func postCompactFailMessage(evalStatePath string) string {
	raw, err := os.ReadFile(evalStatePath) //nolint:gosec // project-local state file
	if err != nil {
		return ""
	}
	var state struct {
		Phases []struct {
			Criteria []struct {
				ID         json.RawMessage `json:"id"`
				Status     string          `json:"status"`
				FailReason json.RawMessage `json:"fail_reason"`
			} `json:"criteria"`
		} `json:"phases"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return ""
	}
	var ids []string
	reason := ""
	for _, p := range state.Phases {
		for _, c := range p.Criteria {
			if c.Status != "fail" {
				continue
			}
			ids = append(ids, jsonScalarToString(c.ID, "?"))
			if reason == "" {
				if r := jsonScalarToString(c.FailReason, ""); r != "" {
					reason = r
				}
			}
		}
	}
	if len(ids) == 0 {
		return ""
	}
	msg := "Last failing criteria: " + strings.Join(ids, ",")
	if reason != "" {
		msg += fmt.Sprintf(" (%s)", reason)
	}
	return msg
}

// jsonScalarToString stringifies a raw JSON scalar (string or number) the
// way python's str() does for the same decoded value; def is returned for a
// missing/null field.
func jsonScalarToString(raw json.RawMessage, def string) string {
	if len(raw) == 0 || string(raw) == "null" {
		return def
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		return n.String()
	}
	return def
}

// postCompactInvariantsMessage re-delivers the compiled statements, using
// the source files for identity and status. Active files without a compiled
// statement are named by the fallback path, with a notice of reduced delivery.
func postCompactInvariantsMessage(cwd, base string) string {
	var invDir string
	for _, d := range []string{filepath.Join(base, "invariants"), filepath.Join(base, "architecture", "invariants")} {
		full := filepath.Join(cwd, d)
		if fi, err := os.Stat(full); err == nil && fi.IsDir() {
			invDir = full
			break
		}
	}
	if invDir == "" {
		return ""
	}
	entries, err := os.ReadDir(invDir)
	if err != nil {
		return ""
	}
	var mdFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			if skipped, _ := sidecar.IsSkipListed(filepath.Join(invDir, e.Name())); skipped {
				continue
			}
			if excluded, _ := sidecar.StatusExcluded(sidecar.KindInvariant, filepath.Join(invDir, e.Name())); excluded {
				continue
			}
			mdFiles = append(mdFiles, e.Name())
		}
	}
	if len(mdFiles) == 0 {
		return ""
	}
	sort.Strings(mdFiles)                                                                                      // matches `ls`'s default alphabetical order
	core, err := os.ReadFile(filepath.Join(cwd, filepath.FromSlash(adapter.RulesDirSegment), "governance.md")) //nolint:gosec // project-local compiled core
	coreExists := err == nil
	items, resolved := postCompactInvariantStatements(core, mdFiles)
	fallbackCount := 0
	refreshCount := 0
	for _, f := range mdFiles {
		if resolved[f] {
			continue
		}
		name := strings.TrimSuffix(f, ".md")
		doc, err := parse.LoadDocument(filepath.Join(invDir, f))
		if err == nil {
			var title string
			for _, line := range strings.FieldsFunc(doc.Frontmatter.Title, func(r rune) bool {
				return strings.ContainsRune("\r\n\u2028\u2029\u0085", r)
			}) {
				if title = strings.TrimSpace(line); title != "" {
					break
				}
			}
			if title != "" {
				name = title
			} else {
				for _, line := range strings.Split(parse.StripFrontmatter(doc.Body), "\n") {
					if strings.HasPrefix(line, "# ") {
						if heading := strings.TrimSpace(strings.TrimPrefix(line, "# ")); heading != "" {
							name = heading
							break
						}
					}
				}
			}
		}
		items = append(items, name)
		fallbackCount++
		if coreExists && postCompactInvariantCoreCandidate(filepath.Join(invDir, f)) {
			refreshCount++
		}
	}
	msg := postCompactInvariantSentence(items)
	if fallbackCount > 0 {
		if !coreExists {
			msg += " Invariant statements were unavailable; only titles are listed."
		} else if refreshCount > 0 {
			msg += fmt.Sprintf(" %d invariant(s) were not in the compiled core; recompiling governance refreshes them.", refreshCount)
		}
	}
	return msg
}

// Phase B promotes only INV- IDs with an unsuppressed directive to the core;
// manual directives alone cannot produce a core statement. For non-empty INV-
// IDs, missing or unloadable sidecars retain the existing refresh notice
// because directive eligibility is unknown.
func postCompactInvariantCoreCandidate(parentPath string) bool {
	id := postCompactFileID(filepath.Base(parentPath))
	if !strings.HasPrefix(id, "INV-") || len(id) <= len("INV-") {
		return false
	}
	sc, err := sidecar.Load(strings.TrimSuffix(parentPath, ".md") + ".edikt.yaml")
	if err != nil {
		return true
	}
	for _, d := range sc.Directives {
		if !slices.Contains(sc.SuppressedDirectives, d.Text) {
			return true
		}
	}
	return false
}

// Only compiled constraint bullets with an exact active file ID are statements.
var postCompactInvariantBulletRe = regexp.MustCompile(`^- (.+?) \(ref: (INV-(?:[A-Z0-9]+(?:-[A-Z0-9]+)*)?)\)\.?$`)
var postCompactFileIDRe = regexp.MustCompile(`^(INV-(?:[A-Z0-9]+(?:-[A-Z0-9]+)*)?)(?:-|$)`)

// Match sidecar.artifactIDFromName: consume whole uppercase/digit segments,
// stopping before the slug. A lowercase first segment still derives INV-.
func postCompactFileID(file string) string {
	base := strings.TrimSuffix(file, ".md")
	if m := postCompactFileIDRe.FindStringSubmatch(base); m != nil {
		return m[1]
	}
	if strings.HasPrefix(base, "INV-") {
		return "INV-"
	}
	return base
}

func postCompactInvariantStatements(core []byte, files []string) (statements []string, resolved map[string]bool) {
	resolved = make(map[string]bool)
	inConstraints := false
	for _, line := range strings.Split(string(core), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if strings.HasPrefix(line, "## ") {
			if inConstraints {
				break
			}
			inConstraints = line == "## Non-Negotiable Constraints"
			continue
		}
		if !inConstraints {
			continue
		}
		match := postCompactInvariantBulletRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		statement := strings.TrimRightFunc(strings.TrimSpace(match[1]), func(r rune) bool {
			return r == '.' || unicode.IsSpace(r)
		})
		if statement == "" {
			continue
		}
		for _, file := range files {
			if postCompactFileID(file) == match[2] {
				statements = append(statements, statement)
				resolved[file] = true
				break
			}
		}
	}
	return statements, resolved
}

func postCompactInvariantSentence(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return fmt.Sprintf("Invariants (%d): %s. These are hard constraints — never violate them.",
		len(items), strings.Join(items, ", "))
}

// postCompactContextMessage mirrors the sed/grep "Context Needed:" bullet
// extraction. Best-effort: this branch is unreachable from the committed
// corpus (see this file's own header comment).
func postCompactContextMessage(planBody []byte, phaseNum string) string {
	lines := extractContextNeededBullets(planBody, phaseNum)
	if len(lines) == 0 {
		return ""
	}
	return "Before continuing, read:\n  " + strings.Join(lines, "\n")
}
