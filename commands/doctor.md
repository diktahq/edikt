---
name: doctor
description: "Validate governance setup and report actionable warnings"
tier_2_dependency: "edikt review"
on_absent: skip-with-warning
effort: normal
context: fork
allowed-tools:
  - Read
  - Glob
  - Grep
  - Bash
---

# edikt:doctor

Validate the entire edikt governance setup and report what's healthy, what's missing, and how to fix it.

CRITICAL: NEVER skip a check or assume it passes — run every check from the Reference section and report an explicit status for each one.

## Arguments

- `--json` — output only the JSON format (see Reference). No progress indicators, no emoji, no prose.

## Instructions

0. If `--json` is in `$ARGUMENTS`, output only the JSON format at the end — no progress indicators, no emoji, no prose.

1. Read `.edikt/config.yaml`. If not found, output `[FAIL] No edikt config found. Run /edikt:init to set up this project.` and stop.

2. Extract `base:` directory from config (default: `docs`). Also extract the `paths:` block (`paths.decisions`, `paths.invariants`, `paths.plans`, `paths.specs`, etc.) — each governance check below resolves against its configured path, falling back to a `{base}`-derived default only when the specific key is absent.

3. Run all checks in parallel where possible. Use the check definitions in the Reference section below. For each check, report `[ok]`, `[!!]`, or `[FAIL]` as defined there.

4. Run checks in this order: Config, Project Context, Decisions, Invariants, Rules, Rule pack freshness, Routed source files, CLAUDE.md sentinel, Hooks (PreToolUse + PreCompact), Hooks (SessionStart + Stop), Product spec, Plans, Auto-memory, Agents, Extensibility, Project templates, Template reference examples, Compiled governance, Linter sync, Evaluator, edikt version.

5. Run the Decision Graph checks from the Reference section. Report findings inline with the other checks.

6. Output the report using the Output Format in the Reference section.

7. If there are warnings or failures, list actionable next steps:
   ```
   Recommendations:
     1. {first issue} — run {command}
     2. {second issue} — run {command}
   ```

8. If everything passes, output:
   ```
   All clear — governance is healthy.

   Next: No action needed — governance is healthy.
   ```

## Reference

### JSON Output Format

```json
{
  "status": "warnings",
  "checks": [
    {"name": "config", "status": "ok", "detail": "valid YAML"},
    {"name": "rules", "status": "warning", "detail": "2 packs outdated"}
  ],
  "summary": {"ok": 12, "warnings": 2, "failures": 0}
}
```

### Check Definitions

**Config:**
```bash
edikt util yaml validate .edikt/config.yaml 2>&1 || echo "INVALID"
```
- `[ok]` if valid YAML
- `[FAIL]` if parse error — show the error

**Project Context:**
- Check if `{base}/project-context.md` exists
- `[ok]` if present, `[!!]` if missing — suggest `/edikt:init`

**Decisions:**
```bash
ls {paths.decisions}/*.md 2>/dev/null | wc -l
```
- `[ok] {paths.decisions}/ — {n} ADRs`
- `[!!]` if directory missing or empty — suggest `/edikt:docs:intake` or creating first ADR

**Invariants:**
```bash
ls {paths.invariants}/*.md 2>/dev/null | wc -l
```
- `[ok] {paths.invariants}/ — {n} invariants`
- `[ok]` if empty (invariants are optional) — note "none defined"

**Rules:**
```bash
ls .claude/rules/*.md 2>/dev/null | wc -l
```
- `[ok] .claude/rules/ — {n} packs installed`
- `[!!]` if empty — suggest `/edikt:init` to install rule packs
- For each rule file, check for `<!-- edikt:generated -->` marker. If missing, note as manually edited (informational, not a warning).

**Rule pack freshness:**

For each `.claude/rules/*.md` file that has the `edikt:generated` marker:
1. Read its `version:` from YAML frontmatter
2. Look up the pack name (filename without `.md`) in the registry
3. Compare versions:
   - Installed version == registry version: no output (already covered by Rules check)
   - Installed version < registry version: `[!!] {name} outdated (installed: {old}, available: {new}) — run /edikt:rules-update`
   - Pack not in registry (custom rule): skip silently

**Routed source files:**

The compiled surfaces cite ADRs and invariants via `(ref: ADR-NNN)` / `(ref: INV-NNN)` tails. This check enumerates those surfaces **from the render manifest** (`.claude/rules/governance/manifest.yaml`) — ambient core, topic files, and skill packages — extracts every cited ID, and verifies each source file exists and is readable at the expected path. Missing source = hard FAIL: any directive that tells the model "read the relevant ADR" resolves to an empty disk lookup.

A surface the manifest lists but that cannot be READ is also a failure, reported by name. Skipping it silently — which this check used to do — makes a manifest pointing at a moved file indistinguishable from a corpus with fewer surfaces, and the check then reports on whatever remains as though that were the whole set.

The enumeration comes from the manifest rather than a directory walk because a walk finds orphans left by a renamed topic and misses anything rendered elsewhere. A project with no manifest yet falls back to the walk, so an upgrade is not a doctor failure.

Implementation: in the tier-2 binary. The check runs automatically as part of `edikt doctor` (see `tools/edikt/cmd/doctor_routed_sources.go`). The markdown surface delegates to the helper; the helper is LLM-agnostic and pure Go.

```bash
edikt doctor
```

- `[ok] Routed sources — {n} of {n} resolve` when every cited ID's source file exists.
- `[FAIL] Missing source for routed directive: {ID} expected at {path}` — one line per missing source, with the literal expected path (path-resolution glob collapsed to the family prefix).
- The check is O(n) in the count of cited IDs (typically ≤20) and must add ≤100ms to `/edikt:doctor` overhead on a realistic repo.

**CLAUDE.md sentinel:**
```bash
grep -q 'edikt:' CLAUDE.md 2>/dev/null
```
- `[ok]` if CLAUDE.md contains a edikt reference
- `[!!]` if missing — suggest `/edikt:init` to generate CLAUDE.md

**Hooks placeholder check (settings.json template substitution):**

Before parsing JSON, grep the raw file for the literal substring `${EDIKT_HOOK_DIR}`:

```bash
if grep -q '\${EDIKT_HOOK_DIR}' .claude/settings.json 2>/dev/null; then
    n=$(grep -c '\${EDIKT_HOOK_DIR}' .claude/settings.json)
    echo "[!!] settings.json contains $n unsubstituted \${EDIKT_HOOK_DIR} placeholders — every hook fires '/bin/sh: /<name>.sh: No such file or directory'. Run /edikt:upgrade to auto-repair (or substitute manually with the absolute path: \$HOME/.edikt/hooks for global mode, <project>/.edikt/hooks for project mode)."
fi
```

**StatusLine type field check:**

Implemented in `edikt doctor` (see `tools/edikt/cmd/doctor_settings_status.go`). The check runs automatically as part of doctor's main loop. The markdown surface delegates to the helper.

Critical signal — fire `[!!]` because a missing `type` field invalidates the WHOLE settings.json from Claude Code's perspective; every hook stops firing too.

The placeholder is meant to be resolved at install time per `commands/init.md:993`. If it survives into the runtime config, Claude Code's shell expansion at hook-fire time produces an empty string and the hook path becomes a literal `/<hook>.sh`. Critical signal — fire `[!!]` not `[!]`.

**Hooks (PreToolUse + PreCompact):**

Inspect `.claude/settings.json` via the existing doctor helpers (no python required — `jq` or shell-native tools are sufficient for these read-only presence checks):

```bash
jq -e '.hooks.PreToolUse // [] | map(select((.matcher // "") | test("Write|Edit"))) | length > 0' .claude/settings.json >/dev/null && echo "PreToolUse:true" || echo "PreToolUse:false"
jq -e '.hooks.PreCompact // [] | length > 0' .claude/settings.json >/dev/null && echo "PreCompact:true" || echo "PreCompact:false"
```

- `[ok] PreToolUse hook (Write|Edit sentinel)` if present
- `[!!] PreToolUse hook missing` — suggest `/edikt:init`
- `[ok] PreCompact hook` if present
- `[!!] PreCompact hook missing` — suggest `/edikt:init`

**Product spec:**
```bash
ls {paths.specs}/SPEC-*/spec.md 2>/dev/null | wc -l
```
- `[ok] {paths.specs}/ — {n} specs` if any found
- `[!!]` if none found — suggest `/edikt:docs:intake` to onboard existing specs

**Plans:**
```bash
ls {paths.plans}/PLAN-*.md 2>/dev/null
```
- `[ok] {n} plans found` — list active ones
- `[!!] No PLAN-*.md found` — suggest `/edikt:sdlc:plan`

**Auto-memory:**
```bash
ENCODED=$(echo "$PWD" | sed 's|/|-|g')
MEMORY="${CLAUDE_HOME:-${CLAUDE_CONFIG_DIR:-${HOME}/.claude}}/projects/${ENCODED}/memory/MEMORY.md"
```
- `[ok] Memory exists ({N} days old, {lines}/200 lines)` if present and fresh
- `[!!] Memory is stale ({N} days old)` — suggest `/edikt:context` to refresh
- `[!!] Memory missing` — suggest `/edikt:context` to create
- `[!!] Memory near limit ({lines}/200 lines)` — if > 180 lines, suggest pruning

**Agents:**
```bash
ls .claude/agents/*.md 2>/dev/null
```
- `[ok] {n} agents installed` if present
- `[--] No agents installed` — suggest `/edikt:init` or `/edikt:agents suggest`
- For each agent, check if it's customized:
  - Contains `<!-- edikt:custom -->` → note as "custom"
  - Listed in `.edikt/config.yaml` `agents.custom` AND its file exists → note as "custom (config)"
  - Report: `[ok] {n} agents installed ({m} custom, {k} default)`
- `agents.custom` and `agents.declined` mean different things. `agents.custom` is for agents the user customised, so an entry with no file at `.claude/agents/{slug}.md` is not "custom (config)": 0.9.1 wrote declined agents there. Report `[!!] agents.custom lists {slug} but .claude/agents/{slug}.md does not exist — /edikt:upgrade moves it to agents.declined`.
- For each slug in `agents.declined` with no file: it was declined, not lost. Report `[--] {slug} declined (agents.declined)`, never as missing or custom. For a slug in `agents.declined` whose file exists: `[!!] {slug} is in agents.declined but installed — /edikt:upgrade removes the stale entry`.

**Extensibility:**
- Check `.edikt/templates/` for template overrides:
  - For each file found: `[ok] Template override: {name}.md`
- Check `.edikt/rules/` for rule overrides:
  - For each file found: `[ok] Rule override: {name}.md`
- Check `rules.{name}.extend` in config: extension files are not supported yet, so a configured one is not applied
  - For each configured: `[!!] Rule extension configured but not applied: {extend_file} — to change a pack, copy it to .edikt/rules/{name}.md and edit there`

**Project templates:**

Check the state of the three per-artifact project templates that `/edikt:<artifact>:new` consults.

For each of the three templates (`.edikt/templates/adr.md`, `.edikt/templates/invariant.md`, `.edikt/templates/guideline.md`):

- **Template present** (`.edikt/templates/<artifact>.md` exists):
  -  (sidecar architecture, v0.6.0): templates MUST NOT contain an in-body `[edikt:directives:start]: #` / `[edikt:directives:end]: #` sentinel block. The block is replaced by the co-located `<artifact>.edikt.yaml` sidecar that `/edikt:<artifact>:new` generates atomically.
  - If the template contains a sentinel block: `[!!] Project {artifact} template contains a legacy [edikt:directives:start] block — stale pre-v0.6.0 shape. Run /edikt:init --reset-templates to regenerate, or remove the block manually.`
  - If no sentinel block: `[ok] Project {artifact} template: .edikt/templates/{artifact}.md ({kind})` where `{kind}` is derived from a marker comment in the template (`Adapted`, `Nygard-minimal`, `MADR-extended`, `Minimal`, `Full`, `Extended`, or `Custom` if no marker).
- **Template absent**:
  - `[!!] Project {artifact} template missing (.edikt/templates/{artifact}.md) — required for v0.3.0+. Run /edikt:init or /edikt:init --reset-templates to set up.`

After the three: classify once, so the summary names the state rather than three lines the reader has to add up (this diagnosis lives here only — `/edikt:upgrade` reports nothing about project templates):
- all three present → nothing more.
- some missing → `[!!] Project templates — Partially configured ({n}/3 missing: {list}). Run /edikt:init --reset-templates to complete the setup; the existing ones are preserved.`
- all three missing on a project whose `edikt_version` is ≥ 0.3.0 → `[!!] Project templates — Broken state: no templates on v{version}. Until they exist, /edikt:<artifact>:new will HARD REFUSE. Run /edikt:init --reset-templates.` This is advisory only — doctor never runs `/edikt:init`.

For the Invariant Record template specifically: always refer to it as "Invariant Record template" in doctor output, not just "invariant template". Uses the formal name consistently.

**Template reference examples (v0.3.0+):**

Resolve the template root, project-mode first (same order as `/edikt:upgrade` §0y-bis):

```bash
EDIKT_TEMPLATES=""
if [ -d ".edikt/current/templates" ]; then
  EDIKT_TEMPLATES=".edikt/current/templates"
else
  _edikt_root_g="${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}"
  if [ -d "$_edikt_root_g/current/templates" ]; then
    EDIKT_TEMPLATES="$_edikt_root_g/current/templates"
  fi
fi
```

Check that the shipped reference examples exist in `$EDIKT_TEMPLATES/examples/`:
```bash
for example in adr-nygard-minimal adr-madr-extended invariant-minimal invariant-full guideline-minimal guideline-extended; do
    if [ -n "$EDIKT_TEMPLATES" ] && [ -f "$EDIKT_TEMPLATES/examples/${example}.md" ]; then
        echo "ok: $example"
    else
        echo "missing: $example"
    fi
done
```

- `[ok] Reference templates installed ({n}/6)` if all six are present.
- `[!!] Reference templates incomplete ({n}/6 found) — run curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash to reinstall` if any are missing.

**Compiled governance:**
- Read the render manifest at `.claude/rules/governance/manifest.yaml`. It is the enumeration of what compile produced; the five checks below are asked of THAT set, not of a directory listing.
  - **Registry present** — `.edikt/topics.yaml` exists and every topic the corpus uses has an approved description (a pending entry is reported with its count, never treated as approved).
  - **Index fresh** — the manifest's recorded hash for `directive-index.yaml` matches the bytes on disk.
  - **Skills installed** — every `kind: skill-package` surface the manifest lists is present and readable.
  - **Ambient under budget** — the ambient core is at or under its token ceiling, stated as chars/4 rather than tokens, with the instrument named in the output.
  - **Route health** — reports any `paths:` glob that matches no file in the project, and any active record that no surface delivers (not the ambient core, a topic file or a skill package). Retired and proposed records are never reported. A project that scopes no paths reports nothing and says so; with no compiled governance, or an unreadable manifest, the check prints that it was not run and why.
  - **Over-broad path globs** — reports each active record’s glob matching at least 20% of git-tracked files, with its record and integer percentage; exempts a topic whose union of globs has only one entry. If tracked files cannot be measured, it says the check was not run.
- `[ok] Compiled governance — ambient core + {n} topic files + {m} skill packages` when the manifest resolves
- `[!!] No compiled governance — run /edikt:gov:compile` if governance.md missing
- **Compile schema version check.** The current schema is `COMPILE_SCHEMA_VERSION = 3`, declared at the top of `commands/gov/compile.md`. For generated `governance.md`:
  - Read `compile_schema_version` from YAML frontmatter.
  - If `< 3`: `[!!] Governance compiled with schema v{n} (current: v3) — run /edikt:gov:compile to regenerate`
  - If `> 3`: `[!!] Governance compiled with schema v{n} — installed edikt only supports v3. Upgrade edikt: curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash`
  - If equal: no output (covered by the `[ok]` line above)
  - Note: `compiled_by` and `compiled_at` HTML comments are informational only. NEVER check them programmatically or use them to determine staleness.
- For each topic file in `governance/`, check `paths:` frontmatter exists:
  - `[ok] governance/{topic}.md — paths: {glob summary}`
  - `[!!] governance/{topic}.md has no paths: frontmatter — run /edikt:gov:compile`
- **Override detection:** For each rule pack in `.claude/rules/`, check if any of its rules conflict with compiled governance directives:
  - `[!!] Rule pack {name}.md may conflict with compiled governance: {brief description}`

**Sidecar Health (v0.6.0):**

For every governance `.md` (ADR, invariant, guideline), doctor verifies the co-located `<artifact>.edikt.yaml` sidecar. The five checks below mirror `tools/edikt/cmd/doctor_sidecar.go` and `website/commands/doctor.md`:

| Check | Severity | What it catches |
|---|---|---|
| `ORPHAN` | Hard fail | A `.edikt.yaml` exists with no sibling `.md` |
| `MISSING` | Hard fail, unless explicitly opted out (see below) | A governance `.md` has no co-located sidecar |
| `PATH MISMATCH` | Hard fail | The sidecar's `path:` field doesn't resolve to the sibling `.md` |
| Schema validation | Hard fail | Sidecar fails `templates/schemas/gov-sidecar.v2.schema.json` |
| `directives: []` | Soft warning | Sidecar exists but has no directives — sidecar may need regeneration |

**Opting an artifact out of `MISSING`.** A `status: proposed` artifact is not
automatically exempt — a proposed ADR can legitimately have a real sidecar
(it just doesn't merge into compiled output until accepted), so forgetting to
compile one is still real signal. For an artifact that is deliberately not
yet projected — pending an acceptance gate, or split out by an owner ruling
that hasn't landed — opt out explicitly with `sidecar: skip` (with an
optional `reason: "…"`) in frontmatter, or a
`<!-- edikt:sidecar:skip reason="…" -->` body marker. This is a different key
from `no-directives:` — that one suppresses an unrelated compile-time warning
and does not affect `MISSING` at all.

```text
SIDECAR HEALTH
  Orphans:           0
  Missing sidecars:  0
  Path mismatches:   0
  Schema failures:   0
  Empty directives:  1

  ⚠ NEEDS REVIEW: ADR-NNN.md has no directives in its sidecar — confirm the
    prose has no rules to extract, or run /edikt:adr:compile ADR-NNN.
```

Hard-fail checks (1–4) exit 1. The empty-directives check is soft — exit 0 with a warning summary. Resolution paths:

- `MISSING` → run `/edikt:<type>:compile <id>` for the artifact.
- `ORPHAN` → delete the stale sidecar (no parent prose)
- `PATH MISMATCH` → fix the `path:` field, then run `:compile` to regenerate canonically
- `directives: []` → confirm the prose is intentionally rule-free, or re-run `:compile`

Every remedy above and in the Delivery Gaps finding ("accepted artifact(s) have no sidecar") that names a compile command (MISSING, PATH MISMATCH, empty directives, anchor drift) runs the installed extraction contract, `edikt doctor --contract-state` prints that contract's state, and a sidecar written under a contract that is not validated must be reviewed against the prose before it is relied on; when the contract is not validated, the MISSING finding, the Delivery Gaps finding and the note that skips the prohibition check for a record with no sidecar each print that same state as a `contract: …` line directly under the remedy, and when it is validated they print nothing extra.

**Linter sync:**
```bash
find . -maxdepth 3 -name ".golangci-lint.yaml" -o -name ".golangci.yaml" -o -name ".eslintrc*" -o -name "eslint.config.*" -o -name "ruff.toml" -o -name ".rubocop.yml" -o -name "biome.json" 2>/dev/null | grep -v node_modules | grep -v .git
ls .claude/rules/linter-*.md 2>/dev/null
```
- For each linter config found with no corresponding `.claude/rules/linter-*.md`: `[!!] {config} found but no linter rules installed — run /edikt:sync`
- For each `.claude/rules/linter-*.md`: compare its mtime to source config mtime. If config is newer: `[!!] Linter config changed since last sync — run /edikt:sync`
- If no linter configs found: skip silently

**Legacy in-body sentinel detection (v0.6.0+):**

Scan every artifact under `{paths.decisions}`, `{paths.invariants}`, `{paths.guidelines}` for a column-0 `[edikt:directives:start]: #` line outside fenced code regions and outside the documentation skip-list. The `edikt` binary handles fence detection and skip-list correctly:

```bash
EDIKT_INVOKER=/edikt:doctor edikt migrate sidecars --dry-run > /tmp/edikt-doctor-sidecar.out 2>&1
```

- Exit 0 and `0 sidecars to create` → report `✓ Legacy sentinels: none detected`.
- Otherwise → report:
  ```
  ✗ Legacy sentinels: {n} artifacts still carry in-body [edikt:directives:start] blocks.
    Run /edikt:upgrade to migrate to v0.6.0 sidecar architecture.
  ```
  Do not enumerate the file list — `/edikt:upgrade` prints the full plan.

**Evaluator:**

Probe the phase-end evaluator's runtime health. The evaluator defaults to headless mode; subagent is a fallback for environments where headless cannot run. This probe catches misconfiguration before it blocks a phase.

1. **Config mode:**
   ```bash
   MODE=$(grep -A1 '^evaluator:' .edikt/config.yaml 2>/dev/null | grep 'mode:' | awk '{print $(2)}' | tr -d '"')
   ```
   - If explicitly set: `[ok] Evaluator config.mode: {value}`
   - If absent (inferred default of `headless`): `[!!] Evaluator config.mode: headless (inferred default — not explicitly set) — run /edikt:config set evaluator.mode headless to make the choice explicit`

2. **Claude CLI on PATH:**
   ```bash
   command -v claude >/dev/null 2>&1
   ```
   - If present: `[ok] Evaluator: claude CLI on PATH ({path from `which claude`})`
   - If absent: `[FAIL] Evaluator: claude CLI not on PATH — install Claude Code CLI`

3. **Headless probe** (only if CLI is on PATH):
   ```bash
   claude -p "echo ok" --allowedTools "Bash" --safe-mode 2>&1
   ```
   Capture exit code and stderr.
   - If exit 0 and output contains `ok`: `[ok] Evaluator: headless probe succeeded (claude -p "echo ok")`
   - If exit non-zero:
     - stderr contains `authentication` or `not logged in`: `[!!] Evaluator: headless probe failed (auth) — run claude login or set ANTHROPIC_API_KEY`
     - stderr contains `permission`: `[!!] Evaluator: headless probe failed (permission) — check file/sandbox permissions`
     - otherwise: `[!!] Evaluator: headless probe failed — exit {code}: {first line of stderr}`

4. **Headless template presence:**
   Check `.edikt/templates/agents/evaluator-headless.md`, `templates/agents/evaluator-headless.md` (project-local repo), and `~/.edikt/templates/agents/evaluator-headless.md`.
   - If found in any: `[ok] Evaluator: headless template present ({path})`
   - If missing everywhere: `[!!] Evaluator: headless template missing — run /edikt:upgrade to refresh templates`

5. **Subagent template presence:**
   Check `.claude/agents/evaluator.md`, `.edikt/templates/agents/evaluator.md`, `templates/agents/evaluator.md`, and `~/.edikt/templates/agents/evaluator.md`.
   - If found in any: `[ok] Evaluator: subagent template present ({path})`
   - If missing everywhere: `[!!] Evaluator: subagent template missing — fallback unavailable. Run /edikt:upgrade to refresh templates`
   - Subagent absence is `[!!]` not `[FAIL]`: headless is primary, subagent is fallback.

6. **Summary verdict** (appended below the above lines):
   - If headless probe passed AND headless template present: `[ok] Evaluator: Ready`
   - Else if subagent template present: `[!!] Evaluator: Degraded — subagent fallback available but cannot execute Bash in sandbox-denied sessions`
   - Else: `[FAIL] Evaluator: Blocked — evaluation will fail. Fix the errors above before running /edikt:sdlc:plan.`

**Fixture characterization rate:**

Read `{specs_dir}/SPEC-*/fixtures.yaml` for each active spec. For each spec that has a `fixtures.yaml` with a `hook-expected-outputs` or `purpose: unit tests` entity:
1. Count records with `status: characterized` and `status: aspirational`.
2. If no fixtures.yaml or no expected-output records found: skip (not an error).
3. If aspirational > 50%: `[!!] Fixture characterization rate is low ({pct}%). Most test expectations are unverified against running code.`
4. If 0% aspirational: `[ok] Fixtures fully characterized ({n} records)`
5. If 1–50% aspirational: `[--] {n} aspirational fixture record(s) — run verified_by commands to characterize`
6. If `EDIKT_DOCTOR_DEEP=1` (opt-in): for each characterized record with `verified_at` older than 90 days, attempt to run `verified_by` (if the command is safe — no rm, no curl, no write). Flag stale records.

**Gate activity (last 7 days):**

Read `~/.edikt/events.jsonl` if present. Parse as JSONL — one JSON object per line. Skip lines that do not parse.

For each event with `"event": "gate_fired"`, check if a subsequent event with `"event": "gate_resolved"` exists with the same `agent` and `finding_prefix` within 7 days. If no matching resolution found: the finding is unresolved.

```python
import json, os, datetime
events_path = os.path.expanduser("~/.edikt/events.jsonl")
if not os.path.exists(events_path):
    print("  No event log found.")
else:
    events = []
    with open(events_path) as f:
        for line in f:
            line = line.strip()
            if line:
                try:
                    events.append(json.loads(line))
                except Exception:
                    pass
    now = datetime.datetime.utcnow()
    cutoff_7d = now - datetime.timedelta(days=7)
    cutoff_30d = now - datetime.timedelta(days=30)
    # Build resolution set
    resolved_keys = set()
    for e in events:
        if e.get("event") == "gate_resolved":
            resolved_keys.add((e.get("agent"), e.get("finding_prefix")))
    unresolved = []
    overrides = []
    for e in events:
        try:
            ts = datetime.datetime.strptime(e["ts"], "%Y-%m-%dT%H:%M:%SZ")
        except Exception:
            continue
        if e.get("event") == "gate_fired" and ts >= cutoff_7d:
            key = (e.get("agent"), e.get("finding_prefix"))
            if key not in resolved_keys:
                unresolved.append(e)
        if e.get("event") == "gate_override" and ts >= cutoff_30d:
            overrides.append(e)
    if unresolved:
        print(f"  Unresolved: {len(unresolved)}")
        for e in unresolved:
            print(f"    {e.get('ts','')} : {e.get('agent','')} gate ({e.get('severity','')}) — no resolution recorded")
    else:
        print("  Unresolved: 0")
    print(f"  Overrides (last 30 days): {len(overrides)}")
```

- If `~/.edikt/events.jsonl` is absent: `  No event log found.` (not an error — events.jsonl is created on first gate fire)
- If unresolved gates found: `[!!] {n} unresolved gate finding(s) in last 7 days — run /edikt:session to sweep`
- If all resolved: `[ok] Gate activity — no unresolved findings`

**PRD/SPEC artifact health:**

Runs four checks against every PRD sidecar (`*.yaml`) under `{paths.prds}` and every SPEC sidecar under `{paths.specs}/SPEC-*/spec.yaml` (or spec frontmatter if no sidecar file). v1 PRDs (no sidecar) are silently skipped.

```bash
PRDS_DIR="{paths.prds}"
SPECS_DIR="{paths.specs}"
INV_DIR="{paths.invariants}"
```

**Check 1 — Orphaned sidecars.**

For each `.yaml` under `$PRDS_DIR`: verify a sibling `.md` with the same stem exists. For each `.md`: verify a sibling `.yaml` exists (if any `.yaml` sidecars exist in the dir, i.e., the project has v2 PRDs; otherwise skip).

Report:
- `[!!] Orphaned sidecar: PRD-NNN.yaml has no PRD-NNN.md` (ERROR)
- `[!!] Orphaned narrative: PRD-NNN.md has no PRD-NNN.yaml` (ERROR, but only when project has ≥1 v2 PRD)
- `[ok] No orphaned sidecars` if all paired

**Check 2 — Schema version.**

For each PRD `.yaml` sidecar (read the `schema_version` key with any YAML-aware tool — `yq` is fine; a 1-line python form is also acceptable, as long as it uses stdlib only):

```bash
edikt util yaml get "$YAML_PATH" schema_version --default missing
```

- `schema_version == "1.0"` → `[ok]`
- `schema_version` absent → `[  ] PRD-NNN: schema_version absent (legacy v2 sidecar). No action needed.` (INFO only)
- `schema_version` unknown (e.g., "2.0" when current is 1.0) → `[!!] PRD-NNN: unknown schema_version "{v}". Sidecar may be from a newer edikt. Run /edikt:upgrade.`

**Check 3 — Sidecar drift.**

For each v2 PRD sidecar with `_sync.md_hash` non-empty:

```bash
CURRENT=$(edikt util hash "$PRD_MD")   # shell guard refuses "hash"? shasum -a 256 "$PRD_MD" | cut -d' ' -f1
```

Compare to `_sync.md_hash`. On mismatch:

- `[!!] PRD-NNN: .md edited since last sync ({_sync.synced_at}). Run /edikt:sdlc:prd:resync PRD-NNN or re-author with /edikt:sdlc:prd PRD-NNN.`

This is informational severity — the PRD is still valid, the sync record is stale.

**Check 4 — Broken references.**

For each v2 PRD sidecar, validate:

- `protections[*].ref` matching `INV-NNN`: verify file exists in `$INV_DIR/`.
  - Missing → `[!!] PRD-NNN: protection INV-942 references non-existent invariant.`
- `source_specs[*]` entries matching `SPEC-NNN`: verify dir matching `SPEC-NNN-*` exists in `$SPECS_DIR/`.
  - Missing → `[!!] PRD-NNN: source_specs references non-existent SPEC-NNN.` (WARN)
- `supersedes:` / `superseded_by:` matching `PRD-NNN`: verify the referenced PRD exists.
  - Missing → `[!!] PRD-NNN: supersede chain references non-existent PRD-NNN.`
- `solution_references[*].path_or_url` starting with `/` (absolute local): verify file exists.
  - Missing → `[!!] PRD-NNN: solution_references path "{path}" does not exist on disk.` (WARN)
- `solution_references[*].path_or_url` matching `figma.com`: skip (opt-in network check not implemented).

For each SPEC sidecar (same pattern):
- `references.adrs[*]` matching `ADR-NNN`: verify in `{paths.decisions}/`.
- `references.invariants[*]` matching `INV-NNN`: verify in `$INV_DIR/`.
- `implements:` matching `PRD-NNN`: verify in `$PRDS_DIR/`.

**Output format:**

```
PRD/SPEC ARTIFACT HEALTH
  Orphaned sidecars: {n}
  Schema version warnings: {n}
  Sidecar drift: {n}
  Broken refs: {n}

  {detail lines grouped by severity}

  {if n=0 across all four checks:}
  [ok] No PRD/SPEC artifact issues.
```

**edikt version:**
```bash
# Resolve the launcher the way commands/upgrade.md 0y does: project-mode first, then PATH.
EDIKT_BIN=""
if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"; fi
# The launcher's own version, then the active payload's VERSION file (the versioned layout
# keeps it at current/, never at ~/.edikt/ itself). Test the variable after the pipeline:
# `||` after a pipe never fires, because `tr` succeeds on empty input.
# Only a value shaped like a version counts: `edikt version` can print the sentinel
# `no version installed`, which `tr` squeezes into `noversioninstalled`. Anything else falls
# through to the VERSION file, then to unknown.
_ver_re='^v?[0-9]+(\.[0-9]+)*(-[0-9A-Za-z.]+)?$'
INSTALLED=""
[ -n "$EDIKT_BIN" ] && INSTALLED=$("$EDIKT_BIN" version 2>/dev/null | tr -d '[:space:]')
printf '%s' "$INSTALLED" | grep -qE "$_ver_re" || INSTALLED=""
if [ -z "$INSTALLED" ]; then
  # The legacy flat layout is a last resort after the active payload.
  _root="${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}"
  for _v in ".edikt/current/VERSION" "$_root/current/VERSION" "$_root/VERSION"; do
    [ -r "$_v" ] || continue
    INSTALLED=$(tr -d '[:space:]' < "$_v")
    printf '%s' "$INSTALLED" | grep -qE "$_ver_re" && break
    INSTALLED=""
  done
fi
[ -z "$INSTALLED" ] && INSTALLED="unknown"
# Same pipe trap as above: `|| echo unknown` never fires after `tr`, so test the variable.
PROJECT=$(grep '^edikt_version:' .edikt/config.yaml 2>/dev/null | awk '{print $(2)}' | tr -d '"')
[ -z "$PROJECT" ] && PROJECT="unknown"
printf 'INSTALLED=%s\nPROJECT=%s\n' "$INSTALLED" "$PROJECT"
```

Use the printed `INSTALLED=` and `PROJECT=` values for `{INSTALLED}` and `{PROJECT}` below; shell variables do not carry between blocks. `PROJECT=unknown` means the config has no `edikt_version:`.

Also check that the binary is not older than the active payload. Read only the exit code, and tell "no launcher resolved" apart from "launcher older than the payload": an unresolved launcher makes no call at all.
```bash
# Each fenced block runs in its own shell, so resolve the launcher again here rather than
# reading EDIKT_BIN from the version block above.
EDIKT_BIN=""
if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"; fi
if [ -z "$EDIKT_BIN" ]; then
  BIN_CHECK=missing
else
  EDIKT_INVOKER=/edikt:doctor "$EDIKT_BIN" version --check >/dev/null 2>&1; BIN_RC=$?
  case "$BIN_RC" in
    0)  BIN_CHECK=ok ;;
    10) BIN_CHECK=older ;;
    *)  BIN_CHECK="unchecked:${BIN_RC}" ;;
  esac
fi
printf 'BIN_CHECK=%s\n' "$BIN_CHECK"
```
- `[ok] edikt binary is not older than the active payload` if `BIN_CHECK=ok`
- `[!!] no edikt binary found (looked for .edikt/bin/edikt, then PATH) — install it: brew install edikt for Homebrew, otherwise curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash` if `BIN_CHECK=missing`
- `[!!] edikt binary is older than the installed payload — upgrade the binary: brew upgrade edikt for a Homebrew install, otherwise re-run the installer (curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash). Check which edikt comes first on PATH: ~/.edikt/bin/edikt, linked from ~/.local/bin, shadows Homebrew's` if `BIN_CHECK=older` (exit 10)
- `[!!] could not check the edikt binary against the payload (version --check exited {BIN_RC}) — it may be too old to know --check; if so, upgrade it as above` for any other `BIN_CHECK=unchecked:{BIN_RC}`
- `[ok] edikt {PROJECT} (installed: {INSTALLED})` if versions match
- `[!!] project on edikt {PROJECT}, installed is {INSTALLED} — run /edikt:upgrade` if they differ
- `[!!] edikt_version not set in .edikt/config.yaml — run /edikt:upgrade` if `PROJECT=unknown`

### Decision Graph Checks

Check the decision graph for consistency. Read all ADRs, invariants, and specs:

1. **ADR contradictions:** For each pair of ADRs with status `accepted`, check if they make contradictory decisions on the same topic. Example: one ADR says "Claude Code only" and another says "support Cursor." Report:
   - `[!!] ADR contradiction: ADR-NNN and ADR-MMM make opposing decisions on multi-tool support`

2. **Rule-invariant consistency:** For each invariant, check if any installed `.claude/rules/*.md` file contradicts it. Example: invariant says "no compiled code" but a rule references TypeScript compilation. Report:
   - `[!!] Rule {name} may conflict with invariant {INV-NNN}: {reason}`

3. **Plan-ADR dependencies:** For each active plan, check if it references any ADRs with status `superseded`. Report:
   - `[!!] PLAN-{NNN} references ADR-{NNN} which is superseded — review plan assumptions`

4. **Invariant enforcement:** For each invariant, check if any rule or hook enforces it. If an invariant exists but nothing references or enforces it:
   - `[!!] INV-{NNN} is not referenced by any rule or hook — consider adding enforcement`

5. **Orphan artifacts:** Check for ADRs, PRDs, or specs that are not referenced by any other artifact (no plan, no spec, no references field points to them):
   - `[!!] ADR-{NNN} is not referenced by any spec or plan — still relevant or supersede?`

6. **Artifact status stale:** Check for PRDs or specs stuck in `draft` status for more than 7 days (based on file mtime):
   - `[!!] PRD-{NNN} has been in draft for {n} days — accept or archive`

   Also check spec-artifacts for stale drafts. For each spec directory at `{specs_path}/SPEC-*/`:
   - Scan files in the directory and subdirectories (`contracts/`, `migrations/`) that are NOT `spec.md`
   - Read status from frontmatter or comment header. Support all formats:
     - YAML frontmatter: `status: draft` between `---` markers
     - Mermaid comment: `status=draft` in `%% edikt:artifact` line
     - YAML comment: `status=draft` in `# edikt:artifact` line
     - SQL comment: `status=draft` in `-- edikt:artifact` line
     - HTML comment: `status=draft` in `<!-- edikt:artifact -->` line
   - If status is `draft` and file mtime > 7 days:
     - `[!!] SPEC-{NNN}/{artifact filename} has been draft for {n} days — review and accept, or remove`

7. **State machine violations:** Check if any spec references a PRD that is not `accepted`, or if any plan references artifacts that are not `accepted`:
   - `[!!] SPEC-{NNN} references PRD-{NNN} which is still in draft — PRD should be accepted first`

### Output Format

```
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
 EDIKT DOCTOR
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

 [ok]   edikt {version} (installed: {installed})
 [ok]   .edikt/config.yaml valid
 [ok]   {base}/project-context.md exists
 [ok]   {paths.decisions}/ — {n} ADRs
 [ok]   {paths.invariants}/ — {n} invariants
 [ok]   .claude/rules/ — {n} packs installed
 [ok]   CLAUDE.md has edikt sentinel
 [ok]   SessionStart hook
 [ok]   Stop hook (artifact suggestions)
 [ok]   PreCompact hook
 [ok]   {paths.specs}/ — {n} specs
 [ok]   {n} plans found
 [ok]   {n} agents installed in .claude/agents/
 [ok]   Memory: {n} days old, {lines}/200 lines
 [ok]   Evaluator: Ready (headless probe succeeded, templates present)

Note: Number all [!!] and [FAIL] items sequentially (#1, #2, #3...) so the user can reference them. [ok] items don't need numbers.
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
 {pass_count} passed, {warn_count} warnings, {fail_count} failures
 {If warnings or failures: "Which issues should I fix? (e.g., #1, #3 or 'all')"}
 Next: Fix the issues above, or say "fix #1, #3" to address specific items.
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
```

### Review modes

Run `EDIKT_INVOKER=/edikt:doctor edikt review config` and show its output verbatim:
both effective values and the winning source (base config, owner state, default,
or review.mode fallback with its source). Working-tree config is not active.
If the binary is absent or the call fails, report review modes unmeasured and
show the diagnostic and `/edikt:upgrade` remedy; never report clean or guess a mode.
