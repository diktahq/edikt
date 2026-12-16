---
name: init
description: "Intelligent onboarding — detect project, infer architecture, install guardrails"
tier_2_dependency: "edikt config"
on_absent: skip-with-warning
effort: normal
allowed-tools:
  - Read
  - Write
  - Edit
  - Bash
  - Glob
  - Grep
  - Agent
stops:
  - id: codex-hooks-opt-in
    class: risk
    default: "no"
    on_silence: safe-side
    prompt: "Enforce rules in interactive Codex sessions?"
  - id: adr-path-handling
    class: selection
    default: adopt
    options: [adopt, migrate, skip]
    on_silence: take-default
    prompt: "Existing architecture decisions were found outside edikt's default path — adopt that path, migrate them, or skip them?"
  - id: guideline-path-handling
    class: selection
    default: adopt
    options: [adopt, migrate, skip]
    on_silence: take-default
    prompt: "Existing guidelines were found outside edikt's default path — adopt that path, migrate them, or skip them?"
  - id: compile-guidelines-now
    class: selection
    default: "yes"
    options: ["yes", "no"]
    on_silence: take-default
    prompt: "Compile these guidelines into governance directives now?"
  - id: adr-template-source
    class: selection
    default: draft-from-majority
    options: [use-team-template, draft-from-majority, pick-reference]
    on_silence: take-default
    prompt: "The existing ADRs have inconsistent styles — is there a team template file to use, or should one be drafted from the majority style?"
  - id: adr-style-handling
    class: selection
    default: adapt
    options: [adapt, start-fresh, write-my-own]
    on_silence: take-default
    prompt: "How should edikt handle the detected ADR style — adapt to it, start fresh from a reference template, or leave the template to you?"
  - id: adr-reference-template
    class: selection
    default: nygard-minimal
    options: [nygard-minimal, madr-extended]
    on_silence: take-default
    prompt: "Which reference ADR template should be used?"
  - id: invariant-style-handling
    class: selection
    default: adapt
    options: [adapt, start-fresh, write-my-own]
    on_silence: take-default
    prompt: "How should edikt handle the detected invariant style — adapt to it, start fresh from a reference template, or leave the template to you?"
  - id: invariant-reference-template
    class: selection
    default: minimal
    options: [minimal, full]
    on_silence: take-default
    prompt: "Which reference invariant template should be used?"
  - id: guideline-reference-template
    class: selection
    default: minimal
    options: [minimal, extended]
    on_silence: take-default
    prompt: "Which reference guideline template should be used?"
---

# edikt:init

Set up edikt governance for a project. Detects what exists, confirms with the user, and generates everything.

CRITICAL: This command requires interactive input. If you are in plan mode (you can only describe actions, not perform them), output this and stop:
```
⚠️  This command requires user interaction and cannot run in plan mode.
Exit plan mode first, then run the command again.
```

CRITICAL: NEVER guess or invent project details. If something is unclear, ask. If an artifact detection is uncertain, skip it and tell the user how to import it manually.

## Instructions

Leave model selection to the active harness.
In Codex, never prompt for Claude models or invoke Claude. In a shared project, resolve choices separately for each harness. The list of governance output platforms does not choose a model provider.
Preserve explicit project choices. During setup, init and onboarding, omit model keys and agent overrides by default. Never persist the current session's model as a project default.
For an explicit override, use only models the selected harness and provider report as available. If discovery is unavailable, ask for a model ID.
For a separate process, omit the model flag to use its host default. If no default is available, ask before dispatch or report that configuration is required in unattended mode.

### 0. Resolve the template root

Every step below that reads a shipped template MUST resolve the template root through this order — project-mode first, never a hardcoded global path (same order as `/edikt:upgrade` §0y-bis):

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

### 0a. Interactive Codex hooks — explicit opt-in

Run this step once per init invocation, before either existing-project or new
project onboarding. Detection must precede any generated `AGENTS.md` or `.codex/`.
If the run is non-interactive (automation, CI, or no human available to answer),
do not ask, do not run the setter, and write nothing for this key. Automation
must never opt in on the user's behalf, including through headless answers.

Check `command -v edikt` first. If absent, warn: `edikt binary not found; install
the edikt helper, then use /edikt:config set codex.hooks.enabled true to opt in.`
Skip this step without changing config. Otherwise run:

```bash
EDIKT_INVOKER=/edikt:init edikt config codex-hooks detect
```

Consume only its exit code: 0 means detected (`.codex/` directory, `AGENTS.md`
file, or a Codex program on PATH); 3 means absent. Show output verbatim. On any
other exit, report detection as unmeasured with the diagnostic and skip opt-in.
Do not execute Codex to detect it.

Only when detected and interactive, show these two statements before the
single `codex-hooks-opt-in` question declared in frontmatter:

Codex will show a folder-trust prompt.
Codex will show a hook-trust prompt.

<!-- stop: codex-hooks-opt-in -->
Ask that question exactly once through the host's question UI or a natural-language
reply. Accept only an explicit yes from the human, never a default, silence,
an inferred preference, or approval of another setup question. Do not re-ask
on an unclear answer. The policy for this invocation is:

| Detection | Run | Answer | Question | Action |
| --- | --- | --- | --- | --- |
| detected | interactive | explicit yes | ask once | set true |
| detected | interactive | any other answer | ask once | write nothing |
| detected | non-interactive | any | do not ask | write nothing |
| absent | any | any | do not ask | write nothing |

Run the following only on an explicit yes. If `.edikt/config.yaml` already
exists, run it now; for new setup, retain that human answer and run it once
immediately after §4 creates config, before governance compile:

```bash
EDIKT_INVOKER=/edikt:init edikt config codex-hooks set true
```

On setter failure, show the diagnostic; do not claim hooks were enabled. Any
other answer leaves this key absent or false and runs no setter, including
`set false`. Preserve an existing explicit team opt-in when onboarding a member;
declining this question changes nothing. Never write the Codex home or Codex trust state.

### 1. Check for Existing Setup

```bash
ls -la .edikt/ 2>/dev/null || echo "No .edikt/ directory"
```

**If `.edikt/config.yaml` exists**, determine the scenario:

- **Member onboarding** (default — user is joining an existing project):

  **Step 0 — edikt version gate (blocking):**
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
    for _v in ".edikt/current/VERSION" "${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}/current/VERSION"; do
      [ -r "$_v" ] || continue
      INSTALLED=$(tr -d '[:space:]' < "$_v")
      printf '%s' "$INSTALLED" | grep -qE "$_ver_re" && break
      INSTALLED=""
    done
  fi
  [ -z "$INSTALLED" ] && INSTALLED="unknown"
  PROJECT=$(grep '^edikt_version:' .edikt/config.yaml 2>/dev/null | awk '{print $(2)}' | tr -d '"')
  printf 'INSTALLED=%s\nPROJECT=%s\n' "$INSTALLED" "$PROJECT"
  ```
  - If `INSTALLED` is a valid version AND `INSTALLED` < `PROJECT`:
    ```
    ❌ edikt version mismatch — your install is older than this project requires.
       Installed: {INSTALLED}
       Required:  {PROJECT}

    Run: curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash
    Then re-run /edikt:init.
    ```
    Stop here.
  - If `INSTALLED` == "unknown": warn but don't block:
    ```
    ⚠️  Could not detect installed edikt version (no launcher answered and no current/VERSION was found).
       Proceeding with checks — results may be unreliable.
    ```

  **Steps 1–6 — Member environment checks:**

  Run these checks and collect results:

  1. **Git identity:**
     ```bash
     git config user.name && git config user.email
     ```
     - ✅ if both set — show name and email
     - ⚠️ if missing — "Set with: git config --global user.name/user.email"

  2. **Claude Code:**
     ```bash
     claude --version 2>/dev/null
     ```
     - ✅ if found — show version
     - ❌ if missing — "Install Claude Code: https://claude.ai/download"

  3. **edikt config:**
     - ✅ (already confirmed by reaching this branch)

  4. **MCP environment variables:**
     Read `.mcp.json` if it exists. For each server entry, check the `env` field for required environment variables. Check each is set:
     - ✅ `{VAR_NAME}` set
     - ⚠️ `{VAR_NAME}` not set — show where to get the value if known (e.g., GitHub tokens page)
     If `.mcp.json` doesn't exist: skip silently.

  5. **Environment hardening:**
     ```bash
     echo "$CLAUDE_CODE_SUBPROCESS_ENV_SCRUB"
     ```
     - ✅ if set to `1`
     - ⚠️ if not set — "Add to shell profile: export CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1"

  6. **Git pre-push hook:**
     ```bash
     ls .git/hooks/pre-push 2>/dev/null
     ```
     - ✅ if exists and executable
     - ⚠️ if missing — offer to install from `$EDIKT_TEMPLATES/hooks/pre-push`
     If `hooks: { pre-push-security: false }` in config: show as "✅ disabled by config"

  **Step 7 — Managed settings detection:**
  ```bash
  ls ~/.claude/managed-settings.json ~/.claude/managed-settings.d/*.json 2>/dev/null
  ```
  If found:
  ```
  Organization policies detected:
    managed-settings.json — enforced by your organization
  ```
  If not found: skip silently.

  **Step 8 — Governance file gap sync:**
  Check for missing governance files (preserve existing behavior):
  - Rule packs listed in config but missing from `.claude/rules/`
  - Hooks configured but not in `.claude/settings.json`
  - Agents listed but missing from `.claude/agents/`
  If gaps exist: offer to sync (fills gaps only — never overwrites existing files).

  **Step 9 — Show shared config:**
  ```bash
  git ls-files .edikt/config.yaml .claude/rules/ .claude/agents/ .mcp.json .github/ 2>/dev/null
  ```
  ```
  Shared config (committed to git):
    .edikt/config.yaml     — project config
    .claude/rules/         — {n} rule packs
    .claude/agents/        — {n} specialist agents
    .mcp.json              — {servers} (keys not committed)
  ```

  **Step 10 — Report:**

  If failures or warnings exist:
  ```
  edikt Member Setup — {repo name}

    {all check results with ✅/⚠️/❌}

  {n} items need attention. Fix them, then re-run /edikt:init.
  ```

  If all green:
  ```
  edikt Member Setup — {repo name}

    {all check results with ✅}

  ✅ All checks passed — you're ready to go!

  Run /edikt:context to load project context.
  ```

- **Reconfigure** (user explicitly wants to change settings): Before any file generation, scan existing `.claude/rules/*.md` for customization:

  **Step 1 — Detect customizations:** For each `.claude/rules/*.md` file:
  - Check for `<!-- edikt:generated -->` tag
  - If tag is present: compute content hash and compare against the template's content hash. If hashes differ, the file was edited but the marker wasn't removed.
  - If tag is absent: file is explicitly customized (user owns it)

  **Step 2 — Show change summary with per-file options:**
  ```
  Reconfiguring edikt.

  Will create:  2 new rule packs (testing.md, api.md)
  Will update:  2 rule packs (from templates, unchanged since install)
  Will preserve: CLAUDE.md (sentinel merge), settings.json (hook merge)

  ⚠ These files have edikt:generated marker but content differs from template:
    .claude/rules/go.md — edited since install

    Per file:
    [1] Overwrite — replace with latest edikt template
    [2] Keep mine — remove the edikt:generated marker so edikt never overwrites this file again
    [3] Show diff — see what changed before deciding

  These files were manually customized (no edikt:generated marker):
    .claude/rules/security.md — will NOT be touched
  ```

  **If user picks [2] (Keep mine):** Remove the `<!-- edikt:generated -->` marker from the file and confirm:
  ```
  ✅ .claude/rules/go.md is now yours.

    edikt will never overwrite this file again.
    You'll still get update notifications via /edikt:rules-update — but updates
    are manual (you review the diff and pick what to merge).

    To go back to edikt-managed: add <!-- edikt:generated --> to the file.
  ```

  Never overwrite files that lack the `<!-- edikt:generated -->` tag. Never silently overwrite files whose content differs from the template — always ask.

### 2. Scan the Project

Show a step indicator:
```
[1/3] Scanning project...
```

Run these scans in parallel:

**Code:**
```bash
ls go.mod package.json composer.json Gemfile pyproject.toml requirements.txt Cargo.toml 2>/dev/null
find . -type f -not -path './.git/*' -not -path './node_modules/*' -not -path './vendor/*' | wc -l
git log --oneline 2>/dev/null | wc -l
```

**Build/Test/Lint:**
```bash
ls Makefile package.json Taskfile.yml justfile 2>/dev/null
ls .golangci-lint.yaml .golangci.yaml .eslintrc* eslint.config.* ruff.toml .rubocop.yml biome.json .prettierrc* 2>/dev/null
ls .github/workflows/*.yml .gitlab-ci.yml 2>/dev/null
```

**AI Config:**
```bash
ls CLAUDE.md .cursorrules .github/copilot-instructions.md .windsurfrules 2>/dev/null
ls .claude/rules/*.md 2>/dev/null
```

**Existing docs:**
```bash
find . -maxdepth 3 -name "ADR-*" -o -name "adr-*" -o -name "*decision*" 2>/dev/null | grep -v .git | grep '\.md$'
ls docs/adr/ docs/decisions/ docs/architecture/decisions/ 2>/dev/null
find . -maxdepth 3 -name "SPEC*" -o -name "spec*" -o -name "PRD*" -o -name "prd*" -o -name "design*.md" 2>/dev/null | grep -v .git | grep '\.md$'
ls docs/project-context.md docs/about.md docs/overview.md 2>/dev/null
ls .env.example .env.sample 2>/dev/null
```

**Archway detection:**
```bash
ls verikt.yaml .archway/ 2>/dev/null
```

**Commit convention detection:**
```bash
git log --oneline -20 2>/dev/null
```

**Database detection:**

Run these checks in order. Collect all signals before deciding type and tool.

```bash
# --- Definitive config/schema signals (high confidence) ---
[ -f prisma/schema.prisma ]            && echo "DB_SIGNAL: sql prisma definitive"
[ -f alembic.ini ]                     && echo "DB_SIGNAL: sql alembic definitive"
[ -f flyway.conf ]                     && echo "DB_SIGNAL: sql flyway definitive"
[ -f liquibase.properties ]            && echo "DB_SIGNAL: sql liquibase definitive"
[ -f changelog.xml ]                   && echo "DB_SIGNAL: sql liquibase definitive"

# Django: manage.py + at least one migrations directory
if [ -f manage.py ]; then
  find . -not -path './.git/*' -not -path './node_modules/*' \
    -path '*/migrations/*.py' 2>/dev/null | head -1 | grep -q . \
    && echo "DB_SIGNAL: sql django definitive"
fi

# Flyway migration directory (definitive if found without flyway.conf)
find . -not -path './.git/*' -path '*/db/migration/*.sql' 2>/dev/null | head -1 | grep -q . \
  && echo "DB_SIGNAL: sql flyway definitive"

# --- go.mod dependency signals (inferred) ---
if [ -f go.mod ]; then
  grep -qF 'lib/pq'             go.mod && echo "DB_SIGNAL: sql - inferred lib/pq"
  grep -qF 'jackc/pgx'          go.mod && echo "DB_SIGNAL: sql - inferred jackc/pgx"
  grep -qF 'go-sql-driver/mysql' go.mod && echo "DB_SIGNAL: sql - inferred go-sql-driver/mysql"
  grep -qF 'mongo-driver'        go.mod && echo "DB_SIGNAL: document - inferred mongo-driver"
  if grep -qE 'aws-sdk-go(-v2)?' go.mod; then
    grep -rqF 'dynamodb' --include='*.go' . 2>/dev/null && echo "DB_SIGNAL: document - inferred aws-sdk-go+dynamodb"
  fi
  grep -qF 'go-migrate'          go.mod && echo "DB_SIGNAL: sql golang-migrate inferred go-migrate"
  grep -qF 'golang-migrate'      go.mod && echo "DB_SIGNAL: sql golang-migrate inferred golang-migrate"
  grep -qF 'go-redis'            go.mod && echo "DB_SIGNAL: key-value - inferred go-redis"
fi

# --- package.json dependency signals (inferred) ---
if [ -f package.json ]; then
  grep -qF '"prisma"'                package.json && echo "DB_SIGNAL: sql prisma inferred prisma"
  grep -qF '"@prisma/client"'        package.json && echo "DB_SIGNAL: sql prisma inferred @prisma/client"
  grep -qF '"mongoose"'              package.json && echo "DB_SIGNAL: document - inferred mongoose"
  grep -qF '"@aws-sdk/client-dynamodb"' package.json && echo "DB_SIGNAL: document - inferred @aws-sdk/client-dynamodb"
  grep -qF '"drizzle-orm"'           package.json && echo "DB_SIGNAL: sql drizzle inferred drizzle-orm"
  grep -qF '"knex"'                  package.json && echo "DB_SIGNAL: sql knex inferred knex"
  grep -qF '"typeorm"'               package.json && echo "DB_SIGNAL: sql - inferred typeorm"
  grep -qF '"ioredis"'               package.json && echo "DB_SIGNAL: key-value - inferred ioredis"
  grep -qF '"redis"'                 package.json && echo "DB_SIGNAL: key-value - inferred redis"
fi

# --- Python dependency signals (inferred) ---
for pyfile in requirements.txt pyproject.toml; do
  if [ -f "$pyfile" ]; then
    grep -qiF 'sqlalchemy' "$pyfile" && echo "DB_SIGNAL: sql - inferred sqlalchemy ($pyfile)"
    grep -qiF 'pymongo'    "$pyfile" && echo "DB_SIGNAL: document - inferred pymongo ($pyfile)"
    grep -qiF 'django'     "$pyfile" && echo "DB_SIGNAL: sql django inferred django ($pyfile)"
  fi
done

# --- Ruby signals (inferred) ---
if [ -f Gemfile ]; then
  grep -qF 'pg'      Gemfile && echo "DB_SIGNAL: sql rails inferred pg"
  grep -qF 'mysql2'  Gemfile && echo "DB_SIGNAL: sql rails inferred mysql2"
  grep -qF 'mongoid' Gemfile && echo "DB_SIGNAL: document - inferred mongoid"
fi

# --- C# signals (inferred) ---
find . -not -path './.git/*' -name '*.csproj' 2>/dev/null | while read f; do
  grep -qF 'EntityFramework' "$f" && echo "DB_SIGNAL: sql ef-core inferred EntityFramework ($f)"
  grep -qF 'Npgsql'          "$f" && echo "DB_SIGNAL: sql ef-core inferred Npgsql ($f)"
done

# --- Elixir signals (inferred) ---
if [ -f mix.exs ]; then
  grep -qF 'ecto_sql' mix.exs && echo "DB_SIGNAL: sql ecto inferred ecto_sql"
fi

# --- Rust signals (inferred) ---
if [ -f Cargo.toml ]; then
  grep -qF 'diesel' Cargo.toml && echo "DB_SIGNAL: sql diesel inferred diesel"
  grep -qF 'sqlx'   Cargo.toml && echo "DB_SIGNAL: sql raw-sql inferred sqlx"
fi
```

After collecting all `DB_SIGNAL` lines, apply these rules to determine `detected_db_type` and `detected_db_tool`:

1. Collect unique DB types from all signals (`sql`, `document`, `key-value`).
2. If only one type → `detected_db_type` = that type.
3. If more than one type → `detected_db_type` = `mixed`.
4. If no signals → `detected_db_type` = `none` (triggers greenfield questions below).
5. For tool: if any definitive signal carries a tool name, use it. If only inferred signals carry a tool, use it but mark as inferred. If no tool in any signal → `detected_db_tool` = none.
6. If type is `document` or `key-value` (and not `mixed`), `detected_db_tool` = none regardless.

Show the user what was found before writing config. Use this format:

For a definitive detection:
```
Database detected:
  Type:  sql (from prisma/schema.prisma)
  Tool:  prisma (definitive)
```

For an inferred detection:
```
Database detected:
  Type:  document (inferred from mongoose in package.json)
  Tool:  not detected
```

For mixed:
```
Database detected:
  Type:  mixed (sql from lib/pq, key-value from go-redis in go.mod)
  Tool:  golang-migrate (inferred from golang-migrate in go.mod)
```

For nothing detected — do NOT show this block yet. Instead, ask the greenfield questions during Step 3 (Configure), integrated into the interview after stack info is confirmed:

```
Database setup (nothing detected from code):
  What database type will you use?
  1. SQL (Postgres, MySQL, SQLite, etc.)
  2. Document (MongoDB, DynamoDB, Firestore, etc.)
  3. Key-Value (Redis, DynamoDB as KV, etc.)
  4. Mixed (multiple types)
  5. Not decided yet
```

If the user selects 1 (SQL) or 4 (Mixed), follow up with:
```
  Migration tool? (press enter to skip)
  golang-migrate | flyway | alembic | django | rails | prisma |
  liquibase | drizzle | knex | ecto | diesel | ef-core | raw-sql
```

If the user selects 2, 3, or 5 — skip migration tool question entirely. Selection 5 → `default_type: auto`.

Present findings — same format for both established and greenfield:

**Established project:**
```
[1/3] Scanning project...

  Code:       Go project, 142 files
              Chi framework, PostgreSQL
  Build:      make build
  Test:       make test
  Lint:       golangci-lint (.golangci-lint.yaml)
  AI config:  CLAUDE.md (34 lines)
  Docs:       3 ADRs in docs/decisions/
  Commits:    conventional commits detected (feat/fix/chore)
```

**If existing ADRs or decision docs were detected**, capture the detected folder path (e.g. `docs/decisions/`) as `$DETECTED_DECISIONS_PATH`. Do the same for invariants if found: `$DETECTED_INVARIANTS_PATH`.

If the detected path differs from edikt's default (`docs/architecture/decisions/` / `docs/architecture/invariants/`), you MUST prompt. With no
human to answer, take the declared default (`adopt`) and record that it was
taken by default rather than answered — adopt moves no files.

<!-- stop: adr-path-handling -->
```
Found 3 existing architecture decisions in docs/decisions/.

How should edikt handle them?
  [1] Adopt   — keep them at docs/decisions/ and configure edikt to use that path (default)
  [2] Migrate — move them to docs/architecture/decisions/ (edikt's default layout)
  [3] Skip    — ignore them, don't import
Choice [1]:
```

**If the user chooses [1] Adopt (or accepts the default):**
- Write `paths.decisions: docs/decisions` (the detected path, without trailing slash) to the generated `.edikt/config.yaml` — do NOT use the edikt default
- Same for invariants if detected in a non-default location
- Do NOT move or copy files — they stay where they are
- After: "Configured edikt to use docs/decisions/ for ADRs. Run `/edikt:gov:compile` to compile them into governance directives."

**If the user chooses [2] Migrate:**
- Read each existing ADR file
- Move to `docs/architecture/decisions/` (edikt's default)
- If the file doesn't follow ADR format (missing status, missing Decision section), convert it: extract the decision, add `status: accepted` frontmatter, preserve the original content
- Write the DEFAULT `paths.decisions: docs/architecture/decisions` to config
- After: "Migrated 3 ADRs to docs/architecture/decisions/. Run `/edikt:gov:compile` to compile them into governance directives."

**If the user chooses [3] Skip** (or the detected path is already the default and no prompt was shown):
- Continue with edikt's default paths
- Remind them they can import later with `/edikt:docs:intake`

**Critical:** whichever choice is made, the generated `.edikt/config.yaml` MUST reflect the actual location of the ADRs. Never leave the default path in config when ADRs live elsewhere. Otherwise `/edikt:gov:compile` and `/edikt:status` will report zero ADRs despite them existing.

### 2a.2 Detected guidelines — Adopt / Migrate / Skip

**If existing guidelines or convention docs were detected** (e.g., files with naming patterns, coding standards, style guides, best practices — often in `docs/`, `guides/`, `conventions/`, or `standards/`), capture the detected path as `$DETECTED_GUIDELINES_PATH`.

If the detected path differs from edikt's default (`docs/guidelines/`), prompt.
With no human to answer, take the declared default (`adopt`) and record that it
was taken by default rather than answered — adopt moves no files.

<!-- stop: guideline-path-handling -->
```
Found {n} existing guidelines/conventions in {path}.

How should edikt handle them?
  [1] Adopt   — keep them at {path} and configure edikt to use that path (default)
  [2] Migrate — move them to docs/guidelines/ (edikt's default layout)
  [3] Skip    — ignore them, don't import
Choice [1]:
```

**If the user chooses [1] Adopt:**
- Write `paths.guidelines: {detected_path}` to `.edikt/config.yaml`
- Do NOT move or copy files
- After: "Configured edikt to use {path} for guidelines. Run `/edikt:guideline:compile` to compile them into governance directives."

**If the user chooses [2] Migrate:**
- Read each guideline file
- Move to `docs/guidelines/`
- If the file doesn't follow guideline format (missing `## Rules` section), convert it: extract rules as MUST/NEVER bullets, add a `## Purpose` section from existing content
- Write `paths.guidelines: docs/guidelines` to config
- After: "Migrated {n} guidelines to docs/guidelines/. Run `/edikt:guideline:compile` to compile them into governance directives."

**If the user chooses [3] Skip:**
- Continue with edikt's default paths
- Remind them they can import later with `/edikt:docs:intake`

**After adoption or migration**, prompt to compile. With no human to answer,
take the declared default (`yes`) and record that it was taken by default
rather than answered.

<!-- stop: compile-guidelines-now -->
```
Would you like to compile these guidelines into governance directives now?
  [1] Yes — run /edikt:guideline:compile (recommended)
  [2] No  — I'll compile later
Choice [1]:
```

If yes, run `/edikt:guideline:compile` to generate their sidecars. Then remind: "Run `/edikt:gov:compile` to include these in the governance index."

**Critical:** the generated `.edikt/config.yaml` MUST reflect the actual location of guidelines. Same rule as ADRs — never leave the default path when guidelines live elsewhere.

### 2b. Project Templates (Adapt mode)

This step runs once per artifact type (ADRs, Invariant Records, guidelines) and generates `.edikt/templates/<artifact>.md` files that future `/edikt:adr:new`, `/edikt:invariant:new`, and `/edikt:guideline:new` commands will use via the lookup chain documented in each `new.md` file.

Per the relevant decision, edikt does NOT ship default templates that auto-install. Per the relevant decision, invariants are called "Invariant Records" (short form `INV`). Each project explicitly chooses its template during init (or writes its own), and the choice is committed to git as `.edikt/templates/<artifact>.md`.

**Re-run protection:** for each artifact type, check if `.edikt/templates/<artifact>.md` already exists. If it does, skip the template step for that artifact type (respecting any prior choice the team made). The `--reset-templates` flag on `/edikt:init` forces regeneration even if templates exist.

**For each artifact type** (ADRs, Invariant Records, guidelines), run the appropriate sub-flow below.

#### 2b.1 ADR template

**If `.edikt/templates/adr.md` already exists** (and `--reset-templates` was NOT passed) — skip this sub-step and print:
```
ADR template: using existing .edikt/templates/adr.md
```

**If existing ADRs were detected in step 2** — run the Adapt flow:

1. **Sample** 2-3 ADRs from the detected decisions path (first 3, or all if fewer than 3).
2. **Analyze structural pattern**:
   - Does the file have YAML frontmatter? Which fields (status, date, decision-makers, supersedes, etc.)?
   - What heading levels are used for the title (`#` or `##`) and for sections (`##` or `###`)?
   - What are the section names and their order? (e.g., "Context", "Decision", "Consequences" vs "Context and Problem Statement", "Decision Drivers", "Considered Options", "Decision Outcome")
   - Are sections prose or bulleted lists?
   - Is there a trailing "References" or "More Information" section?
3. **Check for consistency** across the sampled ADRs. If they all share the same structure, proceed with that structure. If they differ (e.g., 3 MADR-style and 4 Nygard-style), ask (with no human to answer, take the declared
   default `draft-from-majority` and record it as taken by default):
   <!-- stop: adr-template-source -->
   ```
   Your existing ADRs have inconsistent styles:
     {n} follow MADR-style structure
     {m} follow Nygard-minimal structure

   Do you already have a team template file we should use?

     [1] Yes — point me at the file (I'll read it and use it as your project template)
     [2] No — draft a template from the majority style ({majority}) for your review
     [3] No — let me pick from the reference templates instead
   Choice [2]:
   ```
   - Option [1]: ask for the file path, read it, write it to `.edikt/templates/adr.md` verbatim.
   - Option [2]: use the majority style for the Adapt inference below.
   - Option [3]: jump to the "Start fresh" branch below.
4. **Present the three-choice prompt** (with no human to answer, take the
   declared default `adapt` and record it as taken by default):
   <!-- stop: adr-style-handling -->
   ```
   Found {n} existing ADRs in {detected_decisions_path} with a consistent {style_description} style:
     - Frontmatter: {yes|no} ({fields if yes})
     - Sections: {list of sections in order}
     - Prose style: {narrative | bulleted | mixed}

   How should edikt handle this style?
     [1] Adapt       — generate a project template matching your existing style (recommended)
     [2] Start fresh — ignore existing style, pick from reference templates
     [3] Write my own — skip template generation; I'll create .edikt/templates/adr.md manually

   Choice [1]:
   ```
5. **If user picks [1] Adapt**:
   - Generate `.edikt/templates/adr.md` with:
     - The detected frontmatter block (with placeholder values like `{date}`, `{status}`)
     - The detected section headings, in the same order
     - Placeholder prose in each section ("{Describe the context here}", "{State the decision}", etc.)
     - A writing guidance comment at the top noting this template was generated by Adapt mode from N existing ADRs
     - A trailing HTML comment pointing at the co-located sidecar contract: `<!-- Compiled directives live in the co-located ADR-NNN-{slug}.edikt.yaml sidecar. edikt never writes to this .md — edit prose only; run /edikt:adr:compile to regenerate the sidecar. -->`
   - Write to `.edikt/templates/adr.md`.
   - Report: `Generated .edikt/templates/adr.md from detected style (based on {n} ADRs)`.
6. **If user picks [2] Start fresh**:
   - Present the reference template choice (default `nygard-minimal` on
     silence, recorded as taken by default):
     <!-- stop: adr-reference-template -->
     ```
     Pick a reference ADR template:
       [1] Nygard-minimal — Title, Status, Context, Decision, Consequences (5 sections, short)
       [2] MADR-extended  — adds Decision Drivers, Considered Options, Pros/Cons, Confirmation

     Choice [1]:
     ```
   - Copy the chosen reference file to `.edikt/templates/adr.md` verbatim:
     - For [1] Nygard-minimal: copy `$EDIKT_TEMPLATES/examples/adr-nygard-minimal.md`
     - For [2] MADR-extended: copy `$EDIKT_TEMPLATES/examples/adr-madr-extended.md`
   - Report: `Copied reference template ({choice}) to .edikt/templates/adr.md`.
7. **If user picks [3] Write my own**:
   - Do not generate `.edikt/templates/adr.md`.
   - Warn:
     ```
     Skipping ADR template generation. Create .edikt/templates/adr.md manually before running /edikt:adr:new, or re-run /edikt:init to generate one.
     ```

**If no existing ADRs were detected** (greenfield) — skip the Adapt flow. Go directly to the "Start fresh" branch above, showing only the reference template choice and the "Write my own" option. There is no "Adapt" option when there's nothing to adapt from.

#### 2b.2 Invariant Record template

Per the relevant decision, invariants in edikt are formally called **Invariant Records** (short form `INV`).

**If `.edikt/templates/invariant.md` already exists** (and `--reset-templates` was NOT passed) — skip and print:
```
Invariant Record template: using existing .edikt/templates/invariant.md
```

**If existing invariants were detected in step 2** — run the Adapt flow (same pattern as ADR, adapted for invariant-specific sections):

1. Sample 2-3 invariants from the detected invariants path.
2. Analyze structural pattern — frontmatter fields, heading levels, section names (Statement vs Rule, presence of Rationale/Consequences of violation/Implementation/Anti-patterns/Enforcement).
3. Check for consistency; if inconsistent, prompt the user same as ADR (team template / draft from majority / pick reference).
4. Present the three-choice prompt (with no human to answer, take the declared
   default `adapt` and record it as taken by default):
   <!-- stop: invariant-style-handling -->
   ```
   Found {n} existing invariants in {detected_invariants_path} with a consistent {style_description} structure:
     - Sections: {list}
     - Status lifecycle: {Active/Retired | Active/Proposed/Superseded/Retired | custom}

   How should edikt handle this style?
     [1] Adapt       — generate a project Invariant Record template matching your existing style (recommended)
     [2] Start fresh — ignore existing style, pick from reference templates
     [3] Write my own — skip template generation; I'll create .edikt/templates/invariant.md manually

   Choice [1]:
   ```
5. Adapt mode: generate `.edikt/templates/invariant.md` from detected style. **Always include the writing guidance comment** explaining constraint-vs-implementation, present-tense declarative phrasing, and the "not derived from ADRs" principle — even if the detected style doesn't have it. This is edikt's opinion that we commit to teaching every project.
6. Start fresh: show reference template choice (default `minimal` on silence,
   recorded as taken by default):
   <!-- stop: invariant-reference-template -->
   ```
   Pick a reference Invariant Record template:
     [1] Minimal — Statement, Rationale, Consequences of violation, Enforcement (4 sections)
     [2] Full    — adds Implementation and Anti-patterns (6 sections)

   Choice [1]:
   ```
   Copy the chosen reference file to `.edikt/templates/invariant.md`:
   - For [1] Minimal: copy `$EDIKT_TEMPLATES/examples/invariant-minimal.md`
   - For [2] Full: copy `$EDIKT_TEMPLATES/examples/invariant-full.md`
7. Write my own: skip, warn.

**If no existing invariants were detected** — skip directly to the "Start fresh" choice.

#### 2b.3 Guideline template

**If `.edikt/templates/guideline.md` already exists** — skip and print the "using existing" message.

**If existing guidelines were detected** — run the Adapt flow:

1. Sample 2-3 guidelines.
2. Analyze structure — which sections are present (Purpose, Rules, Examples, Rationale, When-NOT-to-apply)?
3. Three-choice prompt (Adapt / Start fresh / Write my own).
4. Adapt: generate `.edikt/templates/guideline.md` from detected pattern. **Always include the requirement that every bullet in `## Rules` must use MUST or NEVER language** — this is the guideline template's hard contract even when the detected style is looser.
5. Start fresh: reference template choice (default `minimal` on silence,
   recorded as taken by default):
   <!-- stop: guideline-reference-template -->
   ```
   Pick a reference guideline template:
     [1] Minimal  — Rules only, with MUST/NEVER requirement (shortest)
     [2] Extended — adds Rationale, Examples (correct/incorrect), When-NOT-to-apply

   Choice [1]:
   ```
   Copy from `$EDIKT_TEMPLATES/examples/guideline-minimal.md` or `$EDIKT_TEMPLATES/examples/guideline-extended.md` to `.edikt/templates/guideline.md`.
6. Write my own: skip, warn.

**If no existing guidelines were detected** — skip to "Start fresh" choice.

#### 2b.4 Summary of generated templates

After processing all three artifact types, print a summary:
```
Project templates configured:
  .edikt/templates/adr.md       — {Adapted | Nygard-minimal | MADR-extended | (skipped)}
  .edikt/templates/invariant.md — {Adapted | Minimal | Full | (skipped)}
  .edikt/templates/guideline.md — {Adapted | Minimal | Extended | (skipped)}

Team members can now edit these templates to customize their structure.
Any edit to a template only affects newly-created artifacts — existing
artifacts are never modified by template changes.
```

**Greenfield (no code detected):**
```
[1/3] Scanning project...

  Code:       no source files detected
  Build:      —
  Test:       —
  Lint:       —
  AI config:  none
  Docs:       none
```

Then ask:
```
What are you building?

  Example: "A multi-tenant SaaS for restaurant inventory.
  Go + Chi, PostgreSQL, DDD with bounded contexts."

Describe yours in a few sentences:
```

If the description is missing stack info, ask ONE follow-up:
```
What language/framework? (e.g., Go + Chi, TypeScript + Next.js)
```

### 3. Configure

Show a step indicator:
```
[2/3] Configuring...
```

**verikt integration:** If `verikt.yaml` was detected in step 2, show:
```
  verikt detected — architecture enforcement handled by archway.
  Skipping architecture rule pack. For full architecture governance,
  see https://verikt.dev
```
Do NOT include `architecture` in the rules list when verikt is present. verikt owns architecture enforcement via its guide, component dependencies, and anti-pattern detectors.

If verikt is NOT detected and the user's description or codebase suggests complex architecture (DDD, hexagonal, multiple bounded contexts), recommend verikt in the summary.

Present rules, agents, and SDLC in a single combined view. Show ALL available options — checked items are recommended based on detection, unchecked items are available to toggle on. Infer defaults from the scan or description.

**Rules** — read the registry at `$EDIKT_TEMPLATES/rules/` to get the full list. Group by tier:

```
Rules (✓ = recommended for your stack):

  Base:
    [x] code-quality       — naming, structure, size limits
    [x] testing            — TDD, mock boundaries
    [x] security           — input validation, no hardcoded secrets
    [x] error-handling     — typed errors, context wrapping
    [ ] api                — REST conventions, pagination, versioning
    [ ] architecture       — layer boundaries, DDD, bounded contexts
    [ ] database           — migrations, indexes, N+1 prevention
    [ ] frontend           — components, state, accessibility
    [ ] observability      — structured logging, metrics, tracing
    [ ] seo                — meta tags, structured data, performance

  Language:
    [x] go                 — error handling, interfaces, goroutines
    [ ] typescript         — strict types, no any, async patterns
    [ ] python             — type hints, PEP 8, pytest
    [ ] php                — strict types, PSR-12, no @ suppression

  Framework:
    [x] chi                — thin handlers, middleware chains
    [ ] nextjs             — App Router, Server Components
    [ ] django             — ORM, views, migrations
    [ ] laravel            — Eloquent, Form Requests, Jobs
    [ ] rails              — Active Record, strong params
    [ ] symfony            — DI, Doctrine, Messenger
```

**Agents** — read the registry at `$EDIKT_TEMPLATES/agents/` to get the full list:

```
Agents (✓ = matched to your stack):

    [x] architect          — architecture review
    [x] backend            — Go patterns
    [x] dba                — PostgreSQL
    [x] docs               — documentation
    [x] qa                 — test strategy
    [ ] api                — API design, contracts
    [ ] compliance         — regulatory requirements
    [ ] data               — data pipelines, warehousing
    [ ] frontend           — UI components, state
    [ ] gtm                — go-to-market strategy
    [ ] mobile             — iOS/Android patterns
    [ ] performance        — profiling, optimization
    [ ] platform           — infra, deployment, CI/CD
    [ ] pm                 — product management
    [ ] security           — OWASP, auth, secrets
    [ ] seo                — search optimization
    [ ] sre                — reliability, observability
    [ ] ux                 — user experience
```

**Codex support** — ask: "Is this project's code also written by Codex?"
If yes, write `platforms: [claude, codex]` in `.edikt/config.yaml`.
If no, omit `platforms` entirely; an absent key defaults to `[claude]`.
With Codex enabled, governance compile writes the root `AGENTS.md` managed
block and `.agents/skills/`. Both must be committed so teammates' Codex
sessions receive the governance instructions. Codex hooks are a separate
explicit opt-in handled once in §0a; platform selection never enables them.

**Governance review** — follow `commands/_shared-review-interview.md`: read-only
named-signal detection pre-selects `standard` for human mode even without signals,
and `off` for loop mode unless a named loop signal recommends `standard`. Ask both
questions once each. Only confirmed answers enter the config below; unanswered
means omit the review block. Offer `templates/ci/edikt-review.yaml` separately and
install it only when explicitly selected, after showing version pins and secret requirements.
Copy an accepted CI template to `.github/workflows/edikt-review.yaml`.

**SDLC** — include in the same view, not a separate prompt:

```
SDLC:
    [x] conventional commits   — detected from git log
    [x] PR template            — GitHub repo detected
    [ ] ticket integration     — Linear, GitHub Issues, or Jira
```

All three sections (Rules, Agents, SDLC) are shown together as ONE screen. One prompt at the end:

```
Toggle items by name (e.g. "add api", "remove chi", "add security",
"tickets linear"), or say "looks good" to proceed.
```

One screen, one confirmation. If the user makes changes, re-display and confirm again.

**Ticket system selection — prerequisite check:**

If the user adds a ticket system (linear/github/jira), immediately check for the required environment variable:

```
Linear selected — needs LINEAR_API_KEY.
  Set it:  export LINEAR_API_KEY="lin_api_..."
  Get one: https://linear.app/settings/api

  I'll add the config. The connection activates once the key is set.
```

### 3b. Rule Preview (value signal)

Before generating, show a preview of one actual rule to prove the configuration will produce useful output. Pick the most relevant rule pack for the detected stack (e.g., `go.md` for Go projects, `typescript.md` for TS projects, `security.md` as fallback).

Read 10-15 lines from that rule template and show:

```
Here's a preview of what Claude will enforce for your project:

  From {pack_name} rules:
  ┌─────────────────────────────────────────
  │ - NEVER use string concatenation for SQL queries — use parameterized
  │   queries or a query builder. String concat is the #1 injection vector.
  │ - MUST wrap all errors with context before returning: include the
  │   operation that failed and any relevant identifiers.
  │ - NEVER log sensitive fields (email, password, token, card) — use a
  │   structured logger with field-level redaction.
  └─────────────────────────────────────────

These rules will fire automatically on every {extension} file Claude touches.

You can change any of them later:

  • Edit directly — modify any file in .claude/rules/ after init
  • Override a pack — copy it to .edikt/rules/{name}.md and edit there
  • Adding rules to a built-in pack with an extension file is not supported yet —
    to change a pack, copy it to .edikt/rules/{name}.md and edit there

Installing now — this writes:

  .edikt/config.yaml, .edikt/.gitignore, docs/project-context.md,
  {n} rule packs into .claude/rules/, the edikt-managed block in CLAUDE.md,
  and the agents and hooks selected above.
```

State what is being written, then write it. `/edikt:init` does not ask
permission to install what it was invoked to install: the host's permission
system and the managed-region guard are the write controls, and a second yes/no
in the prose adds no protection while being the first thing to hang when nobody
is watching. Naming the files first is what the user actually needs — proof
that their answers produced something real, and the customization paths.

### 4. Generate

Show a step indicator and progress during generation:
```
[3/3] Installing...
```

Generate all files, showing each as it completes:

```
  ✓ Config          .edikt/config.yaml
  ✓ Gitignore       .edikt/.gitignore (runtime state coverage)
  ✓ Project context docs/project-context.md
  ✓ Rules           6 packs → .claude/rules/
  ✓ Agents          5 specialists → .claude/agents/
  ✓ Skills          {n} packages → .claude/skills/
  ✓ Hooks           .claude/settings.json (9 behaviors)
  ✓ Schemas         {n} JSON schemas → .edikt/schemas/ (project copies of the payload's)
  ✓ CLAUDE.md       updated (sentinel merge)
  ✓ Directories     docs/architecture/, docs/plans/, docs/product/
  {if PR template}: ✓ PR template    .github/pull_request_template.md
  {if ticket sys}:  ✓ Tickets        .mcp.json (Linear)
  {if linters}:     ✓ Linter sync    .claude/rules/linter-golangci.md
```

#### File generation details

**`.edikt/schemas/`** — copy every `$EDIKT_TEMPLATES/schemas/*.schema.json` the installed version ships (the installed version's set is the manifest for this surface — reconcile against what the version ships, never against what the project happens to have); the artifact commands and the extractor resolve these project-locally and emit `$schema` headers pointing at them. Never a lazy per-command copy: `/edikt:init` installs, `/edikt:upgrade` refreshes.

```bash
mkdir -p .edikt/schemas
for src in "$EDIKT_TEMPLATES"/schemas/*.schema.json; do
  [ -f "$src" ] && cp "$src" ".edikt/schemas/$(basename "$src")"
done
```

**`.edikt/config.yaml`** — Run the version block from Step 0 here even on a fresh project. Use the printed `INSTALLED` value without a leading `v` as the version. If it is `unknown`, stop before writing config and ask the user to activate an edikt version.

When the Codex answer in step 3 is yes, add the top-level line
`platforms: [claude, codex]` to the generated config below. Otherwise omit it.
Omit `codex.hooks.enabled` from generated config. After writing config, apply
only the retained explicit hook opt-in from §0a through its setter, once.

```yaml
# .edikt/config.yaml — generated by edikt:init
edikt_version: {version}
base: docs

stack: [{detected or stated stack}]

# Omit this entire review block if the interview was unanswered.
review:
  mode: {owner-confirmed review.mode: standard or off}
  loop: {owner-confirmed review.loop: standard or off}

paths:
  decisions: {$DETECTED_DECISIONS_PATH if user chose Adopt, else docs/architecture/decisions}
  invariants: {$DETECTED_INVARIANTS_PATH if user chose Adopt, else docs/architecture/invariants}
  plans: docs/plans
  specs: docs/product/specs
  prds: docs/product/prds
  brainstorms: docs/brainstorms
  guidelines: docs/guidelines
  reports: docs/reports
  project-context: docs/project-context.md

rules:
  {name}: { include: all }

# Toggle optional behaviors. All default to true.
# The governance core (rules, compile, drift, review-governance) is always on.
features:
  auto-format: true        # format files after every edit
  session-summary: true    # git-aware "since your last session" on start
  signal-detection: true   # detect ADR/invariant candidates on stop
  plan-injection: true     # inject active plan phase on every prompt
  quality-gates: true      # block on critical findings from gate agents
  evidence-gate: warn      # completion-claim gate posture:
                           # block | warn | educate | disabled. Default warn.

# Post-flight review composition.
# Auto-fires from phase-end-detector.sh after L1 PASS; composes L1 (criteria
# verify) + L2 (governance verifier) + L3 (specialist routing) + synthesis.
# Kill-switch env var: EDIKT_DISABLE_POST_FLIGHT=1 (overrides config).
post-flight:
  enabled: true
  specialists:
    required: []        # Always include these in the L3 set, even if auto-detection misses
    auto: ['*']         # Auto-detect from file-pattern routing in _shared-agent-routing.md
    never: []           # Always exclude — overrides auto AND required

artifacts:
  database:
    # Default database type for artifact generation.
    # spec-artifacts checks spec frontmatter first, then this value, then keyword-scans.
    # Set by edikt:init from code signals. Change only if detection was wrong.
    # Values: sql | document | key-value | mixed | auto
    # auto = detect from spec each time (greenfield or genuinely undecided)
    default_type: {WRITE the resolved type: if detected_db_type is "none", write the user's answer from the greenfield question (sql/document/key-value/mixed) or "auto" if they chose "Not decided yet" (option 5). If detected_db_type is a concrete value, write it. Never write "none", "unknown", or leave absent.}

  {CONDITIONAL sql block — rules:
   - Write the sql: block ONLY when default_type is "sql" or "mixed".
   - When default_type is "document" or "key-value", omit the entire sql: block.
   - When default_type is "auto", omit the sql: block (type unknown at init time).
   - When default_type is "mixed", write the sql: block with the detected or user-provided tool.}
  sql:
    migrations:
      # SQL-only. Only written when default_type is sql or mixed.
      # null (~) = generic SQL with UP/DOWN/BACKFILL/RISK sections.
      # Values: golang-migrate | flyway | alembic | django | rails | prisma |
      #         liquibase | drizzle | knex | ecto | diesel | ef-core | raw-sql | ~ (null)
      tool: {WRITE the detected_db_tool when one was detected (definitive or inferred), the user's answer when asked during greenfield, or "~" when no tool was detected and the user skipped the migration tool question.}

  {MIXED type comment — when default_type is "mixed", add a comment listing each detected DB type and its source signal. Example:
    # detected: sql (lib/pq in go.mod), key-value (go-redis in go.mod)}

  fixtures:
    # Fixture format. yaml is portable — transform to your stack at implementation time.
    # Values: yaml | json | sql
    format: yaml

  versions:
    # Spec versions for generated artifacts. Override if your team pins older versions.
    # openapi: "3.1.0"      # default — OpenAPI spec version for contracts/api.yaml
    # asyncapi: "3.0.0"     # default — AsyncAPI spec version for contracts/events.yaml
    # json_schema: "https://json-schema.org/draft/2020-12/schema"  # default — JSON Schema URI for data-model.schema.yaml

sdlc:
  commit-convention: {choice or "none"}
  pr-template: {true/false}

# Gate severity thresholds per agent domain. Override via EDIKT_GATE_SEVERITY_THRESHOLD.
# Values: critical (default) | warning | info
gates:
  security: warning
  dba: critical
  sre: warning
  architect: warning
  performance: critical
  api: warning
  default: critical
```

**`.edikt/.gitignore`** — Write this nested gitignore so runtime state (compile history, orphan-ADR caches, evaluator verdicts) never gets committed. Git honors nested `.gitignore` files, so this keeps the project root `.gitignore` clean and covers every edikt project automatically. Do NOT overwrite if the file exists.

```
# edikt-managed gitignore — runtime state generated by edikt commands.
# Safe to commit this file itself; the paths below are ephemeral.
state/
```

**`docs/project-context.md`** — Seed from description or codebase analysis. Never overwrite if it already exists.

**`.claude/rules/`** — For each enabled rule, use these EXACT paths. Do NOT search or explore — read directly:

```bash
# Rule template paths (~ = $HOME):
# Base rules:      $EDIKT_TEMPLATES/rules/base/{name}.md
# Language rules:  $EDIKT_TEMPLATES/rules/lang/{name}.md
# Framework rules: $EDIKT_TEMPLATES/rules/framework/{name}.md
#
# Example: to install the "go" rule pack:
#   Read: $EDIKT_TEMPLATES/rules/lang/go.md
#   Write to: .claude/rules/go.md
#
# Example: to install the "code-quality" rule pack:
#   Read: $EDIKT_TEMPLATES/rules/base/code-quality.md
#   Write to: .claude/rules/code-quality.md
```

For each enabled rule:
1. Check for a project override at `.edikt/rules/{name}.md` — if it exists, use it instead of the built-in pack, and print one line: `{name}: using .edikt/rules/{name}.md — it replaces the built-in pack entirely (adding rules to a pack with an extension file is not supported yet)`
2. If it is absent and `.edikt/templates/{name}.md` exists, use that file and print one line telling the user to move it to `.edikt/rules/{name}.md`. Never drop an existing override silently. When both files exist, `.edikt/rules/{name}.md` wins and one line says the `.edikt/templates/{name}.md` file is ignored
3. Otherwise Read the template from the exact path above (base/lang/framework tier)
4. Never append a `rules.{name}.extend` file: extension files are not supported yet, so a configured one is not applied. When `rules.{name}.extend` is set for a pack being installed (block or flow style), print one line: `⚠ {name}: rules.{name}.extend ({file}) is not applied in this version — copy the pack into .edikt/rules/{name}.md and add the rules there`
5. Write to `.claude/rules/{name}.md`

Tier mapping:
- Base: code-quality, testing, security, error-handling, api, architecture, database, frontend, observability, seo
- Lang: go, typescript, python, php
- Framework: chi, nextjs, django, laravel, rails, symfony

If the template file doesn't exist at the expected path:
```
Rule template not found: $EDIKT_TEMPLATES/rules/{tier}/{name}.md
Install edikt globally: curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash
```

**`CLAUDE.md`** — Read the template from `$EDIKT_TEMPLATES/CLAUDE.md.tmpl`. Sentinel merge using `[edikt:start]` / `[edikt:end]` markers. Fill template variables from config.

Resolve before editing: choose the file to create or edit, following symlinks
to a regular file inside the physical project root and validating the resolved
path. Both managed blocks may safely live in `AGENTS.md`; no prompt is needed.
Run this block once before the Read + Edit procedure below. New sentinel format
takes precedence if both exist:
```bash
# edikt-test-block: init-managed-block-resolution
# Resolve parents physically and follow each final link without requiring realpath.
# Link text (minus any project-root prefix) and resolved project-relative paths
# use the allowlist ^[A-Za-z0-9._/-]+$; the quoted physical root may contain spaces or Unicode.
claude_md_path_allowed() {
  case "${1}" in ""|*[!A-Za-z0-9._/-]*) return 1 ;; esac
}
claude_md_resolve() {
  CLAUDE_MD_PATH=""
  CLAUDE_MD_ERROR=""
  CLAUDE_MD_LINK=0
  claude_md_root=$(pwd -P)
  claude_md_target="${1}"
  claude_md_hops=0
  while :; do
    claude_md_parent=$(cd -P -- "$(dirname "$claude_md_target")" 2>/dev/null && pwd -P) || {
      CLAUDE_MD_ERROR="parent cannot be resolved (missing directory or symlink loop)"; return 1
    }
    claude_md_target="$claude_md_parent/${claude_md_target##*/}"
    if [ ! -L "$claude_md_target" ]; then break; fi
    CLAUDE_MD_LINK=1
    claude_md_hops=$((claude_md_hops + 1))
    if [ "$claude_md_hops" -gt 40 ]; then
      CLAUDE_MD_ERROR="symlink loop or more than 40 links"; return 1
    fi
    claude_md_link=$(readlink -n "$claude_md_target" 2>/dev/null && printf '.') || {
      CLAUDE_MD_ERROR="symlink cannot be read"; return 1
    }
    # macOS/GNU readlink -n and a marker preserve target newlines so the
    # allowlist rejects them instead of editing a different file.
    claude_md_link=${claude_md_link%?}
    if ! claude_md_path_allowed "${claude_md_link#"$claude_md_root"/}"; then
      CLAUDE_MD_ERROR="symlink target fails the path allowlist"; return 1
    fi
    case "$claude_md_link" in
      /*) claude_md_target="$claude_md_link" ;;
      *) claude_md_target="$claude_md_parent/$claude_md_link" ;;
    esac
  done
  case "$claude_md_target" in
    "$claude_md_root"/*) ;;
    *) CLAUDE_MD_ERROR="resolved target is outside the project"; return 1 ;;
  esac
  if ! claude_md_path_allowed "${claude_md_target#"$claude_md_root"/}"; then
    CLAUDE_MD_ERROR="resolved target fails the path allowlist"; return 1
  fi
  if [ ! -f "$claude_md_target" ]; then
    if [ "${2}" != create ] || [ "$CLAUDE_MD_LINK" = 1 ] || [ -e "$claude_md_target" ]; then
      CLAUDE_MD_ERROR="target is not a regular file (missing or dangling link)"; return 1
    fi
  fi
  CLAUDE_MD_PATH="${claude_md_target#"$claude_md_root"/}"
  if [ "$CLAUDE_MD_PATH" != "${1}" ]; then CLAUDE_MD_LINK=1; fi
}
CLAUDE_MD_NEEDS_ATTENTION=0
SENTINEL="none"
if ! claude_md_resolve CLAUDE.md create; then
  printf '%s\n' "CLAUDE.md — $CLAUDE_MD_ERROR; fix the path inside the project and rerun /edikt:init"
  CLAUDE_MD_PATH=""; SENTINEL="refused"; CLAUDE_MD_NEEDS_ATTENTION=1
elif grep -qF '[edikt:start]' "$CLAUDE_MD_PATH" 2>/dev/null; then
  SENTINEL="new"
elif grep -qF '<!-- edikt:start' "$CLAUDE_MD_PATH" 2>/dev/null; then
  SENTINEL="old"
fi
if [ -n "$CLAUDE_MD_PATH" ] && [ "$CLAUDE_MD_LINK" = 1 ]; then
  claude_md_note=""
  if [ "$CLAUDE_MD_PATH" = AGENTS.md ]; then claude_md_note="; both blocks live in AGENTS.md"; fi
  printf '%s\n' "CLAUDE.md is a symlink to $CLAUDE_MD_PATH: editing $CLAUDE_MD_PATH$claude_md_note"
fi
```

If `SENTINEL=refused`, skip this artifact and its provenance record; include
it in init's needs-attention count (`CLAUDE_MD_NEEDS_ATTENTION=1`).
From here on, every Read, every Edit and every provenance record in this
section uses `$CLAUDE_MD_PATH`, never the literal `CLAUDE.md`.

Four cases:
- **No CLAUDE.md** (`SENTINEL=none`) — create the file with the new `[edikt:start]` / `[edikt:end]` markers
- **CLAUDE.md exists, no edikt block** (`SENTINEL=none`) — append the edikt block (new markers) at the bottom, leave everything above untouched
- **CLAUDE.md exists, new format** (`SENTINEL=new`) — replace only the content between `[edikt:start]` and `[edikt:end]`, leave everything outside untouched
- **CLAUDE.md exists, old format** (`SENTINEL=old`) — STOP. Do not write. Print exactly: `this CLAUDE.md carries a pre-v0.2 HTML-sentinel managed block; run /edikt:upgrade` — the upgrade flow owns the one rewriter of a project CLAUDE.md's managed block; init never migrates markers.

Never Write the whole file — use Read + Edit.

**Provenance record.** After the block is written (the first three cases; the fourth stops and writes nothing), record where it came from, so `/edikt:upgrade` can tell an unedited block from an edited one without asking. The record lives where `/edikt:upgrade` §2b reads it: `~/.edikt/state/claude-md-managed.json`, a JSON object keyed by the absolute project root. Read the file (treat a missing file as `{}`; if it exists and does not parse, leave it alone and say `provenance record not written: ~/.edikt/state/claude-md-managed.json is unreadable`), set this project's entry, and write the file back, keeping every other project's entry as it was. The entry has exactly these fields:

- `claude_md_path` — `$CLAUDE_MD_PATH`, the resolved file the block was written to, relative to the project root (for example `AGENTS.md` when `CLAUDE.md` links to it).
- `template_hash` — the `md5` of the raw bytes of `$EDIKT_TEMPLATES/CLAUDE.md.tmpl`, before any substitution.
- `template_version` — the installed edikt version.
- `managed_hash` — the `sha256` of the managed block's bytes: the bytes from the `[edikt:start]` line through the `[edikt:end]: #` line inclusive, with no trailing newline, exactly as defined in `/edikt:upgrade` §2b ("The managed block's bytes"). Hash what is now in the file, not what you meant to write.
- `installed_at` — the time of the write, UTC, ISO 8601.

**`.claude/settings.json`** — Read the template from `$EDIKT_TEMPLATES/settings.json.tmpl`. The template contains the placeholder `${EDIKT_HOOK_DIR}` which MUST be substituted before writing. Claude Code runs each hook `command:` through a shell, so variables in it ARE expanded — but nothing sets `EDIKT_HOOK_DIR` in a hook's environment, so a left-over placeholder expands to the empty string and every hook fails with `/bin/sh: /<hook>.sh: No such file or directory`.

**Substitution rule — the portable form.** This file is committed with the project, so it MUST NOT carry one machine's home or checkout path. Replace `${EDIKT_HOOK_DIR}` with one of the anchored tokens the host's shell expands at hook-fire time:
- Global mode (hooks live in the user's edikt home): `$HOME/.edikt/hooks`.
- Project mode (hooks ship inside the project, under `<project_root>/.edikt/hooks`): `"$CLAUDE_PROJECT_DIR"/.edikt/hooks` — the variable quoted, so a project path containing a space stays one word.

These are the only tokens `edikt install settings` accepts besides an absolute path (`ValidateHookDir`: `$HOME/`, `$CLAUDE_PROJECT_DIR/`, or either double-quoted and followed by `/`; braces, `$HOMEX`, a mid-path `$`, `..` and command substitution are refused). The project token contains `"`, so substitute into the parsed command strings and re-serialize — never paste it raw into the JSON text, where the quote would end the string. NEVER leave the literal `${EDIKT_HOOK_DIR}` in the final settings.json.

Do NOT invent or modify hook filenames — the template contains the correct paths. If settings.json exists, merge hooks from the substituted template — preserve existing non-edikt settings. The exact hook filenames are: `session-start.sh`, `pre-tool-use.sh`, `post-tool-use.sh`, `stop-hook.sh`, `pre-compact.sh`, `post-compact.sh`, `user-prompt-submit.sh`, `subagent-stop.sh`, `instructions-loaded.sh`.

**PR template** — Only install `.github/pull_request_template.md` if it does NOT already exist. Never overwrite.

**`.mcp.json`** — If ticket system selected, add MCP server config. If `.mcp.json` exists, merge.

**Directories** — Create all directories from paths config. Add a minimal README.md to each governance directory:

```markdown
<!-- {paths.decisions}/README.md -->
# Architecture Decisions

Capture decisions with: "save this decision" or /edikt:adr:new

Format: ADR-NNN-title.md
```

```markdown
<!-- {paths.invariants}/README.md -->
# Invariants

Capture hard constraints with: "that's a hard rule" or /edikt:invariant:new

Format: INV-NNN-title.md
```

```markdown
<!-- {paths.plans}/README.md -->
# Plans

Create execution plans with: "let's plan this" or /edikt:sdlc:plan

Format: PLAN-NNN-title.md
```

```markdown
<!-- {paths.prds}/README.md -->
# Product Requirements

Write PRDs with: "write a PRD for X" or /edikt:sdlc:prd

Format: PRD-NNN-title.md
```

```markdown
<!-- {paths.specs}/README.md -->
# Technical Specifications

Write specs with: "write a spec for X" or /edikt:sdlc:spec

Format: SPEC-NNN-title/spec.md
```

**Specialist agents** — Use these EXACT paths. Do NOT search or explore:

```bash
# Agent template path: $EDIKT_TEMPLATES/agents/{name}.md
# Write to: .claude/agents/{name}.md
#
# Example: to install the "architect" agent:
#   Read: $EDIKT_TEMPLATES/agents/architect.md
#   Write to: .claude/agents/architect.md
```

For each enabled agent from step 3, follow this install sequence — do not shortcut:

**a. Load substitutions** — Read `$EDIKT_TEMPLATES/agents/_substitutions.yaml` once (reuse for all agents). It maps config path keys to their default path strings.

**b. Compute hash** — Compute the md5 of the raw source template file before any modification. This is `edikt_template_hash`. Command:
- macOS: `md5 -q $EDIKT_TEMPLATES/agents/{name}.md`
- Linux: `md5sum $EDIKT_TEMPLATES/agents/{name}.md | awk '{print $(1)}'`

Hash before substitution. This is the stable anchor for upgrade comparison — it records "what the template looked like when installed," not "what the installed file looks like after customization."

**c. Apply path substitutions** — For each entry in `_substitutions.yaml`:
1. Read `config.paths.<config_key>` from `.edikt/config.yaml`
2. If the configured path differs from `default`, replace every occurrence of `default` in the template content with the configured path
3. If the configured path equals `default`, skip (no-op)

**d. Apply stack filter** — Read `stack:` from `.edikt/config.yaml`. If stack is empty (`[]`) or absent, skip this step entirely — all content is kept verbatim. If stack is non-empty:
1. Scan for unterminated markers: a `<!-- edikt:stack:... -->` with no matching `<!-- /edikt:stack -->`. If found, log a warning and skip filtering for this file entirely (fail-safe: better to include too much than to corrupt the agent).
2. For each well-formed `<!-- edikt:stack:<langs> --> … <!-- /edikt:stack -->` block:
   - Parse `<langs>` as a comma-separated list
   - If any lang in `<langs>` is present in `stack`, keep the block content and strip the marker lines
   - If no lang intersects, delete the entire block (markers + content)

**e. Update frontmatter** — The installed file must have these two fields in its YAML frontmatter:
```yaml
edikt_template_hash: "<md5 computed in step b>"
edikt_template_version: "<INSTALLED>"   # the INSTALLED value resolved in Step 0
```
If the frontmatter already contains `edikt_template_hash` or `edikt_template_version` (reinstall scenario), update those values in place. Otherwise append them before the closing `---`.

The version field records which edikt release installed this agent. Use the `INSTALLED` variable from Step 0, not a hardcoded string — the correct value differs across releases and is authoritative from the installed payload.

The version field records when the agent was installed, not when it was last touched. Write it once at install and never bump it on upgrade-preserved files.

**f. Write** — Write the processed content to `.claude/agents/{name}.md`.

**Skills** — For every directory under `$EDIKT_TEMPLATES/skills/`, read its `SKILL.md` and write it, byte-identical (no substitutions, no stack filtering — these are edikt's own on-demand methodology packages, not project-specific rule packs), to `.claude/skills/{name}/SKILL.md`:

The write guard treats `.claude/skills/edikt-*/SKILL.md` as generated output and refuses a tool write to it; the in-progress marker is the signal init and upgrade already use for their own writes, so install each skill in this order, one tool call per step:

1. Create the marker, in one Bash call:

```bash
# edikt-test-block: skill-install-open
mkdir -p .edikt/state && touch .edikt/state/.migration-in-progress
```

2. Write `.claude/skills/{name}/SKILL.md` with the Write tool, content byte-identical to `$EDIKT_TEMPLATES/skills/{name}/SKILL.md`.

3. Verify and remove the marker, in one Bash call that removes it whether or not the comparison passes:

```bash
# edikt-test-block: skill-install-close
cmp -s "$EDIKT_TEMPLATES/skills/{name}/SKILL.md" ".claude/skills/{name}/SKILL.md"; rc=$?; rm -f .edikt/state/.migration-in-progress; exit $rc
```

4. Report the skill installed only when that comparison passed; otherwise report it NOT installed and say why. Never leave the marker behind, including when step 2 is refused or interrupted: if the Write fails, still run step 3 before anything else. A marker left on disk switches the write guard off for the whole project.

These always install — they carry edikt's governance methodology (deciding what qualifies as an ADR vs. invariant vs. guideline, and when to record nothing), not stack-dependent content, so there is no enable/disable step to run first.

**Agents: the registry is the subject set.** Install every slug in `$EDIKT_TEMPLATES/agents/_registry.yaml`'s `always:` list, not a hand-kept list in this file — the same walk `/edikt:upgrade` performs, for the same reason: a dispatch to an agent that is not installed falls back to a general-purpose agent adopting the prompt, so the review reads as a specialist's without one having run.

**Linter sync** — If linter configs were found, run `/edikt:sync` logic.

**Import existing artifacts** — For findings from step 2:
- **Confident** (clear ADRs, Makefile commands, .cursorrules): act on them
- **Uncertain** (ambiguous docs): skip with a hint showing the exact prompt to import later

### 4b. Generate Sidecars for Seeded/Adopted Artifacts

After all artifacts are written or imported (steps 2a, 2a.2, and any bootstrap example artifacts seeded above), generate the co-located `<artifact>.edikt.yaml` sidecar for each artifact that does not already have one. v0.6.0 stores generated directive metadata in sidecars — `/edikt:gov:compile` refuses to run if any artifact lacks a sidecar.

On a fresh install the `sidecar-extractor` agent was written to `.claude/agents/` moments ago in step 4, so its `subagent_type` will not resolve in this session — expect these dispatches to use the fallback in `commands/_shared-agent-routing.md` § "Fallback: agent installed this session". This is normal on init.

```bash
SIDECAR_COUNT=0
for f in {paths.decisions}/ADR-*.md {paths.invariants}/INV-*.md {paths.guidelines}/*.md; do
  [ -f "$f" ] || continue
  # Skip README/index stubs — they are navigation files, not governed artifacts.
  case "$(basename "$f")" in
    README.md|readme.md|index.md) continue ;;
  esac
  base="${f%.md}"
  if [ -f "$base.edikt.yaml" ]; then continue; fi
  # Dispatch the per-artifact :compile (which dispatches the locked sidecar-extractor agent).
  case "$f" in
    *decisions*)  /edikt:adr:compile "$(basename "$base")" ;;
    *invariants*) /edikt:invariant:compile "$(basename "$base")" ;;
    *guidelines*) /edikt:guideline:compile "$(basename "$base")" ;;
  esac
  [ -f "$base.edikt.yaml" ] && SIDECAR_COUNT=$((SIDECAR_COUNT + 1))
done
```

If `SIDECAR_COUNT > 0`, print:
```
  ✓ Sidecars       Created {N} sidecars.
```

If `SIDECAR_COUNT == 0` (no artifacts present yet — common in greenfield), skip the line entirely. Sidecars will be generated when the user creates their first artifact via `/edikt:adr:new`, `/edikt:invariant:new`, or `/edikt:guideline:new` (each of which dispatches the sidecar-extractor agent on completion, per Phase 4).

**Important:** never write sidecars for documentation-mention artifacts. `edikt debug skip-listed <path>` is the canonical predicate; honor whatever it skips.

**Conditional compile** — if `SIDECAR_COUNT > 0`, or any `*.edikt.yaml` already exists under `{paths.decisions}`, `{paths.invariants}`, or `{paths.guidelines}` (pre-existing sidecars from an earlier run/adopt), run `/edikt:gov:compile` now and print:
```
  ✓ Governance    compiled
```
Otherwise (no sidecars generated and none pre-existing — pure greenfield with no artifacts yet), skip the compile and keep the existing reminder from the paragraph above.

If Codex was enabled, report whether compile wrote `AGENTS.md` and
`.agents/skills/`. Remind the user to commit both with `.edikt/config.yaml`;
if compile was deferred, explain that these outputs appear on the first
governance compile and must then be committed.

### 5. Summary

```
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
✅ edikt initialized: {project name}
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

  Rules:   6 packs — code-quality, testing, security,
           error-handling, go, chi
  Agents:  5 specialists — architect, qa, backend, dba, docs
  Skills:  {n} on-demand packages — {list installed skill names}
  Hooks:   auto-format on edit, context on session start,
           plan injection on every prompt, compaction recovery,
           decision detection on session end
  {If gov:compile ran in §4b}: Governance: compiled
  {Else}: Governance: run /edikt:gov:compile once you've captured your first ADR or invariant

  {If imported}: Imported: 3 ADRs from docs/decisions/

What changed:
  Before: Claude starts every session with no knowledge of your decisions.
  After:  Claude reads {n} rule packs, {m} agents review your work, and
          {k} hooks enforce standards automatically.

  Claude will now:
  {Pick 3 concrete examples from the installed rules and agents. Match
   the user's stack. Examples by stack:}
  {Go}:     ✓ Wrap all errors with context before returning (go rules)
  {Go}:     ✓ Flag naked error returns without wrapping (error-handling rules)
  {TS}:     ✓ Reject `any` types and require strict mode (typescript rules)
  {DB}:     ✓ Route DBA review on migration files (dba agent)
  {Always}: ✓ Flag hardcoded secrets in any file (security rules)
  {Always}: ✓ Auto-format code after every edit (PostToolUse hook)

  Try it — ask Claude to write a function and watch it follow
  your project's patterns.

  Commit .edikt/, .claude/, and docs/ to git — your team gets
  identical governance automatically.

  To undo: git checkout . && rm -rf .edikt/ (before committing)

  Next: Start building! Claude now follows your governance rules automatically.

  Note: Agents register at session start — restart Claude Code to
        dispatch them natively. Until then, commands fall back
        automatically.
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
```

Key formatting rules for the summary:
- Name behaviors, not mechanisms ("auto-format on edit" not "PostToolUse hook")
- One concrete before/after to demonstrate the transformation
- Single next step: start building. No list of 4 equal alternatives. The agent-restart caveat note is the one permitted addition.
- Undo instructions for safety
- Commit reminder for teams

---

REMEMBER: NEVER guess project details or invent content. If uncertain, skip and tell the user the exact prompt to handle it manually. The init must feel trustworthy — every action should be explainable. Show progress throughout — the user should always know where they are and how much is left.

## Reference

### MCP Server Configs

**Linear:**
```json
"linear": {
  "type": "http",
  "url": "https://mcp.linear.app/sse",
  "authorization_token": "${LINEAR_API_KEY}"
}
```
Required: `LINEAR_API_KEY` — https://linear.app/settings/api

**GitHub Issues:**
```json
"github": {
  "type": "stdio",
  "command": "npx",
  "args": ["-y", "@modelcontextprotocol/server-github"],
  "env": { "GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_TOKEN}" }
}
```
Required: `GITHUB_TOKEN`

**Jira:**
```json
"jira": {
  "type": "stdio",
  "command": "npx",
  "args": ["-y", "mcp-atlassian"],
  "env": {
    "JIRA_URL": "${JIRA_URL}",
    "JIRA_USERNAME": "${JIRA_USERNAME}",
    "JIRA_API_TOKEN": "${JIRA_API_TOKEN}"
  }
}
```
Required: `JIRA_URL`, `JIRA_USERNAME`, `JIRA_API_TOKEN`
