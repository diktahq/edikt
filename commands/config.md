---
name: config
description: "View and modify edikt project configuration"
tier_2_dependency: "edikt"
on_absent: skip-with-warning
effort: low
allowed-tools:
  - Read
  - Write
  - Edit
  - Bash
---

# edikt:config

View, query, and modify `.edikt/config.yaml`. Provides discovery of all configuration keys, validation on writes, and natural-language config changes.

CRITICAL: This command requires interactive input. If you are in plan mode (you can only describe actions, not perform them), output this and stop:
```
⚠️  This command requires user interaction and cannot run in plan mode.
Exit plan mode first, then run the command again.
```

## Arguments

- No argument: show all config sections with current values
- `get {key}`: show a specific key's value, default, and where it's used
- `set {key} {value}`: validate and write a config value

## Instructions

### 0. Config Guard

If `.edikt/config.yaml` does not exist, output:
```
No edikt config found. Run /edikt:init to set up this project.
```
And stop.

### Review configuration

Review keys are read from the committed config at the diff base. Defaults are
`review.mode: standard`, `review.rounds: 2` (1-5), and
`review.budget_tokens: 150000` (positive integer). An absent review block enables
standard mode. A working-tree or HEAD edit never changes the active review;
the change must reach the diff base. A base with no config or an empty-tree
base uses defaults. Standard sends back must findings and surfaces should
findings; off launches nothing and exits 0.

`edikt review set-mode <standard|off>` is the owner's terminal command, refuses
non-terminal stdin, and writes `.edikt/state/review/mode`. That local override
wins over the base config. Do not run it on the owner's behalf. Config edits
here change the committed team preference only after it reaches the diff base.

`review.loop: standard|off` governs only journey 3: a worktree with an explicit
lane, or the launcher with an explicit lane. Absent follows the effective
`review.mode`; present wins in either direction. The owner can set its separate
state with `edikt review set-mode <standard|off> --scope loop`, which requires a
terminal and writes `.edikt/state/review/mode-loop`. CI ignores owner state.
An invalid loop value exits 21. Loop off is unreviewed, never clean.

When showing config, run `EDIKT_INVOKER=/edikt:config edikt review config` if the
binary is available and display its output verbatim (both effective values and
winning sources: base config, owner state or default; absent loop names the
review.mode source). On absence or failure, show active review modes as unmeasured
with the diagnostic; never infer them from the working-tree config.

### No argument — Show all config

Read `.edikt/config.yaml`. Output every section with current values and defaults:

```
edikt config — {project_name or repo directory name}

 VERSION
 ──────
 edikt_version: {value}

 PLATFORMS
 ─────────
 platforms: {value}                  (default: [claude])
 agents_md.max_block_bytes: {value}   (default: 16384)
 codex.hooks.enabled: {true|false}    (default: false)
 codex.review.route: {value}          (default: auto)

 PATHS
 ─────
 decisions:    {value}     (default: docs/architecture/decisions)
 invariants:   {value}     (default: docs/architecture/invariants)
 guidelines:   {value}     (default: docs/guidelines)
 plans:        {value}     (default: docs/plans)
 specs:        {value}     (default: docs/product/specs)
 prds:         {value}     (default: docs/product/prds)
 brainstorms:  {value}     (default: docs/brainstorms)
 reports:      {value}     (default: docs/reports)
 project-context: {value}  (default: docs/project-context.md)

 FEATURES
 ────────
 auto-format:       {true|false}   (default: true)
 session-summary:   {true|false}   (default: true)
 signal-detection:  {true|false}   (default: true)
 plan-injection:    {true|false}   (default: true)
 quality-gates:     {true|false}   (default: true)

 ARTIFACTS
 ─────────
 database.default_type:   {value}   (default: auto)
 sql.migrations.tool:     {value}   (default: ~)
 fixtures.format:         {value}   (default: yaml)
 versions.openapi:        {value}   (default: 3.1.0)
 versions.asyncapi:       {value}   (default: 3.0.0)
 versions.json_schema:    {value}   (default: https://json-schema.org/draft/2020-12/schema)

 SDLC
 ────
 commit-convention:  {value}   (default: conventional)
 pr-template:        {value}   (default: false)

 IDS
 ───
 fr_pattern:  {value}   (default: ^FR-\d{3,}$)
 sr_pattern:  {value}   (default: ^SR-\d{3,}$)
 ac_pattern:  {value}   (default: ^AC-\d{3,}-\d+$)

 AGENTS
 ──────
 custom:   {list or none}
 declined: {list or none}

 GATES
 ─────
 gates.security:     {value}   (default: critical)
 gates.dba:          {value}   (default: critical)
 gates.sre:          {value}   (default: critical)
 gates.architect:    {value}   (default: critical)
 gates.performance:  {value}   (default: critical)
 gates.api:          {value}   (default: critical)
 gates.default:      {value}   (default: critical)
 (EDIKT_GATE_SEVERITY_THRESHOLD env var overrides all gates per-invocation)

 HOOKS
 ─────
 pre-push-security:          {true|false}   (default: true)
 injection.bounce-budget:    {N}            (default: 8, floor: 1)

 HEADLESS
 ────────
 {headless.answers entries or "not configured"}

 RULES
 ─────
 {rule toggles or "none" for markdown-only projects}

 STACK
 ─────
 {detected stack or "not set"}

Use /edikt:config get {key} for details on a specific key.
Use /edikt:config set {key} {value} to change a value.
```

For keys not present in the config file, show the default value with `(default)` label. For keys present, show the actual value.

Only render the IDS block when the config file has an `ids:` section — projects on the default ID scheme don't see it.

### `get {key}` — Show key details

Read `.edikt/config.yaml`. Look up the key using dot notation (e.g., `artifacts.versions.openapi`).

Output:
```
{key}: {current value or "not set (default: {default})"}

  Default:     {default value}
  Valid values: {list of valid values}
  Used by:     {which commands read this key}
  Description: {what this key controls}
```

Use the Key Reference table below for defaults, valid values, used-by, and descriptions.

If the key doesn't exist in the reference table:
```
Unknown config key: {key}

Run /edikt:config to see all available keys.
```

### `set {key} {value}` — Validate and write

1. Look up the key in the Key Reference table.
2. If the key doesn't exist in the reference → reject:
   ```
   Unknown config key: {key}
   Run /edikt:config to see all available keys.
   ```
3. Validate the value against the key's valid values. If invalid → reject:
   ```
   Invalid value "{value}" for {key}.
   Valid values: {list}
   ```
4. Read `.edikt/config.yaml`.
5. If the key's parent section doesn't exist, create it.
6. Write the value. Preserve all existing comments and formatting.
7. Output:
   ```
   ✅ {key}: {old value} → {new value}
   ```

**Special validation rules:**
- `codex.hooks.enabled`: accept only literal `true` or `false`. For this key,
  replace steps 4–6 with the tier-2 setter below; never edit the key directly.
- `codex.review.route`: Must be `auto`, `subagent` or `launcher`; an absent key means `auto`.
- `edikt_version`: NEVER allow setting this directly. Output: `edikt_version is managed by /edikt:init and /edikt:upgrade. Do not set it manually.`
- `paths.*`: Validate the directory exists (warn if it doesn't, but allow — init may create it later)
- `platforms`: Must be a list containing `claude`, with optional `codex`; reject unknown values. An absent key defaults to `[claude]`.
- `agents_md.max_block_bytes`: Must be a positive integer. Compile fails if the managed block exceeds this byte limit rather than cutting the block.
- `review.loop`: Must be `standard` or `off`; absent follows `review.mode`; writes team config only.
- `review.mode`: Must be `standard` or `off`; this writes team config for the diff base, never the local mode override.
- `review.rounds`: Must be an integer from 1 to 5.
- `review.budget_tokens`: Must be a positive integer.
- `features.*`: Must be `true` or `false`
- `artifacts.database.default_type`: Must be one of `sql | document | key-value | mixed | auto`
- `artifacts.versions.openapi`: Must match pattern `N.N.N`
- `artifacts.versions.asyncapi`: Must match pattern `N.N.N`
- `sdlc.commit-convention`: Must be one of `conventional | none`
- `ids.*`: Must compile as a regular expression. If it doesn't, reject: `Invalid value "{value}" for {key} — not a valid regular expression.`

## Key Reference

| Key | Default | Valid values | Used by | Description |
|-----|---------|-------------|---------|-------------|
| `edikt_version` | — | *(read-only)* | init, doctor, upgrade | Project's edikt version |
| `platforms` | `[claude]` | list of `claude`, `codex`; `claude` required | gov compile, doctor | Delivery platforms; adding `codex` generates the root `AGENTS.md` block and `.agents/skills/`, which must be committed |
| `codex.hooks.enabled` | `false` | `true`, `false` | init, gov compile, doctor | Explicit project opt-in to interactive Codex hooks; compile also requires `codex` in `platforms` |
| `codex.review.route` | `auto` | `auto`, `subagent`, `launcher` | gov compile, doctor, review | How a Codex session starts the governance review. `launcher` starts a separate review process; `subagent` has the session spawn the generated `edikt-reviewer` agent. `auto` currently resolves to the launcher: no Codex version is recorded as confirmed for fresh-context review. Choosing `subagent` does not establish that the reviewer starts from a fresh context. An unattended run (including CI), or a review not running in Codex, uses the launcher whatever this key says. Without `codex` in `platforms`, compile uses the launcher and removes the reviewer agent definition it generated |
| `agents_md.max_block_bytes` | `16384` | positive integer | gov compile | Maximum managed `AGENTS.md` block size in bytes; compile fails rather than cutting an oversized block |
| `review.mode` | `standard` | `standard`, `off` | review | Mode from committed config at the diff base; owner terminal override wins |
| `review.loop` | follows `review.mode` | `standard`, `off` | review | Loop route only; base config then owner mode-loop override |
| `review.rounds` | `2` | integer 1-5 | review | Maximum review rounds |
| `review.budget_tokens` | `150000` | positive integer | review | Estimated input token budget |
| `base` | `docs` | any path | all commands | Base directory for governance artifacts |
| `paths.decisions` | `docs/architecture/decisions` | any path | adr:new, compile, doctor | ADR directory |
| `paths.invariants` | `docs/architecture/invariants` | any path | invariant:new, compile, doctor | Invariant Records directory |
| `paths.guidelines` | `docs/guidelines` | any path | guideline:new, compile | Team guidelines directory |
| `paths.plans` | `docs/plans` | any path | plan, status | Execution plans directory |
| `paths.specs` | `docs/product/specs` | any path | spec, artifacts | Technical specs directory |
| `paths.prds` | `docs/product/prds` | any path | prd | PRD directory |
| `paths.brainstorms` | `docs/brainstorms` | any path | brainstorm | Brainstorm artifacts (gitignored by default) |
| `paths.reports` | `docs/reports` | any path | audit, drift | Drift reports, audits (gitignored by default) |
| `paths.project-context` | `docs/project-context.md` | any file path | context, init | Project identity file |
| `features.auto-format` | `true` | `true`, `false` | PostToolUse hook | Format files after edits |
| `features.session-summary` | `true` | `true`, `false` | SessionStart hook | Show changes since last session |
| `features.signal-detection` | `true` | `true`, `false` | Stop hook | Detect uncaptured ADR/invariant candidates (advisory — a suggestion, never a requirement) |
| `signals.adr_candidate` | `quiet` | `quiet`, `eager` | Stop hook | `quiet` fires only when a rejected alternative, a reversal cost, and a re-litigation risk are all named in the session; `eager` fires on decision language alone (advisory — a suggestion, never a requirement) |
| `features.plan-injection` | `true` | `true`, `false` | UserPromptSubmit hook | Inject active plan phase |
| `features.quality-gates` | `true` | `true`, `false` | SubagentStop hook | Block on critical agent findings |
| `artifacts.database.default_type` | `auto` | `sql`, `document`, `key-value`, `mixed`, `auto` | artifacts | Database type for artifact generation |
| `artifacts.sql.migrations.tool` | `~` | `golang-migrate`, `flyway`, `alembic`, `django`, `rails`, `prisma`, `liquibase`, `drizzle`, `knex`, `ecto`, `diesel`, `ef-core`, `raw-sql`, `~` | artifacts | SQL migration tool |
| `artifacts.fixtures.format` | `yaml` | `yaml`, `json`, `sql` | artifacts | Fixture format |
| `artifacts.versions.openapi` | `3.1.0` | semver string | artifacts | OpenAPI spec version |
| `artifacts.versions.asyncapi` | `3.0.0` | semver string | artifacts | AsyncAPI spec version |
| `artifacts.versions.json_schema` | `https://json-schema.org/draft/2020-12/schema` | JSON Schema URI | artifacts | JSON Schema version for document-mongo |
| `sdlc.commit-convention` | `conventional` | `conventional`, `none` | plan, session | Commit convention |
| `sdlc.pr-template` | `false` | `true`, `false` | init | PR template enabled |
| `ids.fr_pattern` | `^FR-\d{3,}$` | any valid regex | prd, spec, spec-review | Functional requirement ID pattern. Override for custom artifact-ID schemes — component-coded IDs like `FR-PR-001` require e.g. `^FR-[A-Z]+-\d{3,}$` |
| `ids.sr_pattern` | `^SR-\d{3,}$` | any valid regex | spec | Spec requirement ID pattern. Override alongside `ids.fr_pattern` when the project uses a component-coded scheme |
| `ids.ac_pattern` | `^AC-\d{3,}-\d+$` | any valid regex | prd, spec | Acceptance criterion ID pattern. The middle segment mirrors the FR number, so a custom `ids.fr_pattern` usually needs a matching AC pattern (e.g. `^AC-[A-Z]+-\d{3,}-\d+$`) |
| `hooks.pre-push-security` | `true` | `true`, `false` | pre-push hook | Pre-push secret scanning |
| `evaluator.preflight` | `true` | `true`, `false` | plan (step 11) | Pre-flight criteria validation before phases start |
| `evaluator.phase-end` | `true` | `true`, `false` | plan (phase evaluation) | Phase-end evaluation after phases complete |
| `evaluator.mode` | `headless` | `headless`, `subagent` | plan, evaluator agent | Execution mode — headless (separate claude -p) or subagent (forked in session) |
| `evaluator.max-attempts` | `5` | positive integer | plan | Max phase retries before marking phase as stuck |
| `evaluator.model` | `inherit` | `inherit` or a supported evaluator model | plan (headless mode) | Omit the model flag to use the host default unless explicitly configured |
| `defaults.plan_model` | unset | explicit model supported by the selected host | plan | Leave unset for session inheritance |
| `extractor.model` | `inherit` | `inherit`, or any value passing shape validation | gov compile (Phase A) | Sidecar-extractor's frontmatter model; `inherit` means no `model:` key — the subagent inherits the dispatching session's model |
| `agents.custom` | `[]` | list of agent slugs | upgrade, doctor | Agents you customised: the file exists and upgrade never overwrites it |
| `agents.declined` | `[]` | list of agent slugs | upgrade, doctor | Optional agents you turned down: not installed, not offered again on upgrade. `/edikt:agents add` removes the slug |
| `gates.<agent>` | `critical` | `critical`, `warning`, `info` | SubagentStop hook | Severity threshold for the named agent gate. `critical` = block on critical only; `warning` = block on warning and above; `info` = block on any finding |
| `gates.default` | `critical` | `critical`, `warning`, `info` | SubagentStop hook | Fallback threshold for agents not individually configured |

### Set Codex hooks either way

Check `command -v edikt` before calling the setter. If absent, warn `edikt binary
not found; install the edikt helper to set codex.hooks.enabled` and stop this
operation without writing. After validating the requested boolean, run exactly
the matching command:

```bash
EDIKT_INVOKER=/edikt:config edikt config codex-hooks set true
EDIKT_INVOKER=/edikt:config edikt config codex-hooks set false
```

Run one, never both. Consume only the exit code and show diagnostics verbatim;
report a change only on exit 0. The setter atomically changes only the project
key while preserving the rest of `.edikt/config.yaml`. It never writes the
Codex home or grants trust. Enabling hooks adds a folder-trust prompt and a
hook-trust prompt in Codex; the human must answer those there. Run
`/edikt:gov:compile` to apply the setting to generated project hooks.

---

After any `set` operation, output:
```
✅ Config updated.

Next: Run /edikt:doctor to verify governance health.
```
