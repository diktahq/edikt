---
name: upgrade
description: "Upgrade edikt in this project — launcher version check, then hooks, agents, and rules"
effort: normal
allowed-tools:
  - Read
  - Write
  - Edit
  - Glob
  - Grep
  - Bash
  - AskUserQuestion
stops:
  - id: managed-block-no-provenance
    class: risk
    default: keep
    on_silence: safe-side
    prompt: "The managed block in CLAUDE.md has no recorded provenance — replace or keep?"
  - id: managed-block-template-moved
    class: risk
    default: keep
    on_silence: safe-side
    prompt: "The managed block's template moved and its content diverged — replace or keep?"
  - id: agent-template-conflict
    class: risk
    default: skip
    on_silence: safe-side
    prompt: "This agent's template moved and you have local edits — apply, keep, merge, or skip?"
  - id: agent-user-divergence
    class: risk
    default: skip
    on_silence: safe-side
    prompt: "This agent has content not in the template — apply the template, keep yours, or skip?"
  - id: apply-upgrades
    class: risk
    default: "no"
    on_silence: safe-side
    prompt: "Apply these upgrades?"
  - id: repair-user-scope-settings
    class: risk
    default: "no"
    on_silence: safe-side
    prompt: "The user-scope settings file has an unsubstituted hook dir or a statusLine without type — repair it in place?"
  - id: remove-user-scope-duplicates
    class: risk
    default: "no"
    on_silence: safe-side
    prompt: "Remove the duplicate user-scope hook registrations from the user's settings file?"
  - id: offer-reextract
    class: selection
    default: "no"
    options: ["yes", "no", "remind-me-later"]
    on_silence: take-default
    prompt: "Artifacts are on an earlier extraction contract — run the re-extraction now?"
---

# edikt:upgrade

Upgrade edikt to the latest version and update this project's hooks, agents, and rule packs. Detects major-version jumps and redirects to the installer when needed.

## Arguments

- `$ARGUMENTS` — Optional. `--offline` skips the remote version check. `--no-review` is not applicable to this command.

## Instructions

### 0. Mark upgrade as in-progress

Create the marker file `.edikt/state/upgrade-in-progress` at the start of orchestration:

```bash
mkdir -p .edikt/state && touch .edikt/state/upgrade-in-progress
```

The stop-hook (`templates/hooks/stop-hook.sh`) short-circuits to `{"continue": true}` while this marker is present. Without the marker, the stop-hook's drift detector and ADR-candidate signal detector fire on every Claude turn during this command's orchestration — by definition the user is mid-fix, and seeing "⚠ Some artifacts have stale sidecars" 30+ times during the resync is noise.

You MUST remove the marker on every exit path — success, user-cancel, error. The simplest discipline: trap-style cleanup. At the end of EVERY exit point in this command (final summary, cancellation prompt, error halt), run:

```bash
rm -f .edikt/state/upgrade-in-progress
```

If you forget, the user's stop-hook stays muted across future sessions. Use a final cleanup step in this command's flow to belt-and-suspenders the removal regardless of the path taken.

### 0z. Check for Updates

If `--offline` is in `$ARGUMENTS`, skip the remote version check (0b through 0f) and proceed to Step 1. Still resolve the launcher (0y) and run the binary check (0y-ter): it needs no network, and Step 1 onward must not run on a binary older than the commands.

#### 0y. Resolve the launcher binary

Every step below that invokes the launcher (`edikt version`, `edikt upgrade --yes`) MUST resolve it through this order, most-specific first, and MUST use the resolved path — not a bare `edikt` call — from this point on. Claude runs each fenced block as its own shell call, and shell variables do not survive between calls, so every later block that calls the launcher repeats this resolution at its top (the guarded form below keeps a value already set):

```bash
EDIKT_BIN=""
if [ -x ".edikt/bin/edikt" ]; then
  EDIKT_BIN=".edikt/bin/edikt"                  # the canonical project-mode
                                                 # marker — install.sh itself
                                                 # defines project-mode
                                                 # installed as this exact
                                                 # path existing (install.sh
                                                 # line 225), nothing else.
                                                 # Unambiguous: no content
                                                 # other than edikt's own
                                                 # installer ever creates it,
                                                 # so it is safe to check
                                                 # first for every consumer.
# There is deliberately no relative-path rung here. A project has no local
# bin/ holding the launcher — install and upgrade put it on PATH — and a
# relative rung would also let an unrelated binary of the same name in a
# downstream project's build directory shadow the real install.
elif command -v edikt >/dev/null 2>&1; then
  EDIKT_BIN="edikt"                             # global install on PATH
fi
```

If `EDIKT_BIN` is empty, treat it the same as "launcher missing" in 0c/0d below — do not fall through to a bare `edikt` call, which silently resolves to whatever a stale global install or dev build happens to be on PATH and can report a version, or a feature set, that does not match this project's actual install.

#### 0y-ter. Binary not older than the payload

`edikt upgrade --yes` fetches and activates a new payload and never replaces the binary, and `edikt version` prints the payload's version. A binary older than the payload therefore reports the payload's version while lacking its flags and behaviour, and nothing says so. Ask the binary. This runs once now, before anything is fetched or touched, and again in 0e right after a self-upgrade activates a new payload. Read only the exit code; do not parse the output:

```bash
# Each fenced block runs in its own shell: resolve the launcher here (the 0y order), do not rely on 0y's variable.
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
if [ -z "$EDIKT_BIN" ]; then
  echo "BIN_CHECK=none"
else
  EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" version --check; BIN_RC=$?
  if [ "$BIN_RC" -eq 0 ]; then echo "BIN_CHECK=ok"; else echo "BIN_CHECK=stop:${BIN_RC}"; fi
fi
```

`BIN_CHECK=ok`: the binary is not older than the active payload. Continue. `BIN_CHECK=none` is the "launcher missing" case handled in 0c/0d, not this one: continue to 0c. `BIN_CHECK=stop:{rc}` means the binary is older than the payload, or too old to know `--check` (an unknown flag exits non-zero, which is the same answer). On `BIN_CHECK=stop`, STOP here. Do not fetch, and do not touch agents, hooks, settings or rules; remove `.edikt/state/upgrade-in-progress` first. Show the binary's own stderr line as-is if it printed one, then tell the user:

```
The resolved edikt binary is older than the commands that were just installed
(or too old to say). Upgrade the binary first, then run /edikt:upgrade again.

  Homebrew install:  brew upgrade edikt
  Project install:   curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash -s -- --project --ref v1.0.0
  Global installer:  curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash -s -- --ref v1.0.0

Check which edikt comes first on PATH (`command -v edikt`). ~/.edikt/bin/edikt,
linked from ~/.local/bin, shadows Homebrew's, so a brew upgrade can leave the old binary running.
```

#### 0y-bis. Resolve the template root

The same class of bug as launcher resolution, one layer up: every step below that reads a shipped template (agent files, rule packs, `settings.json.tmpl`, `commands/gov/compile.md`, schemas) MUST resolve the template root through this order — never a hardcoded `~/.edikt/templates/...` path — and MUST use the resolved root from this point on:

```bash
EDIKT_TEMPLATES=""
if [ -d ".edikt/current/templates" ]; then
  EDIKT_TEMPLATES=".edikt/current/templates"        # project-mode: the
                                                       # canonical versioned
                                                       # template payload
                                                       # `install.sh --project`
                                                       # creates. Same
                                                       # `current/` symlink
                                                       # chain the launcher
                                                       # itself resolves
                                                       # through (use.go's
                                                       # repairExternalSymlinks)
                                                       # — not a separate
                                                       # convention.
else
  _edikt_root_g="${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}"
  if [ -d "$_edikt_root_g/current/templates" ]; then
    EDIKT_TEMPLATES="$_edikt_root_g/current/templates"  # global install
  fi
fi
```

**Why this matters, concretely:** a project-mode install with no global install has no `~/.edikt/templates/` at all. Every agent-template and rule-pack comparison that reads the hardcoded global path was silently comparing against a directory that does not exist — reading zero templates, not the wrong templates, with nothing in the output distinguishing that from "everything is already up to date." If `EDIKT_TEMPLATES` is empty, treat it the same as "templates not found" in §1 below — do not fall through to the hardcoded global path.

#### 0a. Read the installed version

```bash
# The resolved launcher's VERSION output, falling back to the active payload's VERSION file.
# `a || b | c` parses as `a || (b | c)`, so the launcher's output was never stripped, and an
# empty result looked like a version. Strip each source, then test the variable.
# Only a value shaped like a version counts: `edikt version` can print the sentinel
# `no version installed`, which `tr` squeezes into `noversioninstalled`. Anything else falls
# through to the VERSION file, then to unknown.
_ver_re='^v?[0-9]+(\.[0-9]+)*(-[0-9A-Za-z.]+)?$'
# Each fenced block runs in its own shell: resolve the launcher here (the 0y order), do not rely on 0y's variable.
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
INSTALLED_VERSION=""
[ -n "$EDIKT_BIN" ] && INSTALLED_VERSION=$("$EDIKT_BIN" version 2>/dev/null | tr -d '[:space:]')
printf '%s' "$INSTALLED_VERSION" | grep -qE "$_ver_re" || INSTALLED_VERSION=""
if [ -z "$INSTALLED_VERSION" ]; then
  for _v in ".edikt/current/VERSION" "${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}/current/VERSION"; do
    [ -r "$_v" ] || continue
    INSTALLED_VERSION=$(tr -d '[:space:]' < "$_v")
    printf '%s' "$INSTALLED_VERSION" | grep -qE "$_ver_re" && break
    INSTALLED_VERSION=""
  done
fi
[ -z "$INSTALLED_VERSION" ] && INSTALLED_VERSION="unknown"
printf 'INSTALLED_VERSION=%s\n' "$INSTALLED_VERSION"
```

`unknown` is not a release, so the channel guard in 0d treats it like a channel and skips the self-upgrade.

Strip any leading `v` from INSTALLED_VERSION for comparisons.

#### 0b. Fetch the latest stable release

The launcher subcommand (`edikt upgrade`) and this slash command both discover the
newest release through the GitHub releases API. Discovery returns a **tag name**;
every URL that then downloads or executes anything is built from that pinned tag,
never from a branch ref.

```bash
# Primary: GitHub releases API (used by launcher)
LATEST_TAG=$(curl -fsSL --max-time 15 \
  "https://api.github.com/repos/diktahq/edikt/releases/latest" 2>/dev/null \
  | grep '"tag_name"' | head -1 | awk -F'"' '{print $(4)}')
LATEST_VERSION=$(printf '%s\n' "$LATEST_TAG" | sed 's/^v//')
if ! printf '%s' "$LATEST_VERSION" | grep -qE '^[0-9]+\.[0-9]+\.[0-9]+$'; then
  LATEST_VERSION=""
fi
printf 'LATEST_VERSION=%s\n' "$LATEST_VERSION"
```

**Fetch failed** (no network, timeout, empty response):
```
⚠ Could not check for updates (network unavailable). Proceeding with installed version.
  To skip this check: /edikt:upgrade --offline
```
Proceed to Step 1 normally.

#### 0c. Launcher presence check

Check whether the resolved launcher (0y) responds:

```bash
# Each fenced block runs in its own shell: resolve the launcher here (the 0y order), do not rely on 0y's variable.
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
LAUNCHER_OK=0
[ -n "$EDIKT_BIN" ] && "$EDIKT_BIN" version >/dev/null 2>&1 && LAUNCHER_OK=1
printf 'LAUNCHER_OK=%s\n' "$LAUNCHER_OK"
```

#### 0d. Self-upgrade decision — channel guard first, then major-version detection

The block below reads `INSTALLED_VERSION` (0a), `LATEST_VERSION` (0b) and `LAUNCHER_OK` (0c). Each was printed as a `NAME=value` line by its own block; shell variables do not carry between blocks, so set those three values at the top of this block from the printed lines. Report the resulting `SELF_UPGRADE` value in the same shell call.

An installed version is either a release (`X.Y.Z`, optional leading `v`) or a
channel name such as `dev` (a dev-linked checkout, D36). Only a release is
comparable to the latest release. Before this guard existed, `dev` went through
`awk -F. '{print $(1)+0}'`, became major 0, and every 0.x release then took the
self-upgrade branch below — `edikt upgrade --yes` would have replaced the
operator's dev install with a release build (D41 (a); bok escaped it only by
running `--offline`).

```bash
# edikt-test-block: version-channel-guard
# Inputs: INSTALLED_VERSION, LATEST_VERSION, LAUNCHER_OK. Output: SELF_UPGRADE.
SELF_UPGRADE=none   # none | skip | major | minor
if ! printf '%s' "$INSTALLED_VERSION" | grep -qE '^v?[0-9]+\.[0-9]+\.[0-9]+$'; then
  printf '%s\n' "installed version is a channel (${INSTALLED_VERSION}); self-upgrade skipped"
  SELF_UPGRADE=skip
elif [ -z "$LATEST_VERSION" ]; then
  echo "self-upgrade check skipped: latest version unknown (the release fetch in 0b failed or was skipped)" >&2
  SELF_UPGRADE=none
else
  INSTALLED_REL="${INSTALLED_VERSION#v}"; LATEST_REL="${LATEST_VERSION#v}"
  INSTALLED_MAJOR=$(printf '%s' "$INSTALLED_REL" | awk -F. '{print $(1)+0}')
  LATEST_MAJOR=$(printf '%s' "$LATEST_REL" | awk -F. '{print $(1)+0}')
  if [ "${LAUNCHER_OK:-0}" != 1 ] || [ "$LATEST_MAJOR" -gt "$INSTALLED_MAJOR" ]; then
    SELF_UPGRADE=major
  elif [ "$LATEST_MAJOR" -eq "$INSTALLED_MAJOR" ]; then
    # Same major: compare ORDER, not inequality — a downgrade (LATEST < INSTALLED,
    # e.g. a local snapshot ahead of the last published release) must never
    # read as "differs, therefore upgrade". Anchored above to X.Y.Z, so both
    # sides are plain release triples here; a pre-release never reaches this
    # branch (PC-05: it took the channel arm instead — ordering a pre-release
    # against a release is not reimplemented here in tier-1 shell).
    INSTALLED_MINOR=$(printf '%s' "$INSTALLED_REL" | awk -F. '{print $(2)+0}')
    INSTALLED_PATCH=$(printf '%s' "$INSTALLED_REL" | awk -F. '{print $(3)+0}')
    LATEST_MINOR=$(printf '%s' "$LATEST_REL" | awk -F. '{print $(2)+0}')
    LATEST_PATCH=$(printf '%s' "$LATEST_REL" | awk -F. '{print $(3)+0}')
    if [ "$LATEST_MINOR" -gt "$INSTALLED_MINOR" ] || { [ "$LATEST_MINOR" -eq "$INSTALLED_MINOR" ] && [ "$LATEST_PATCH" -gt "$INSTALLED_PATCH" ]; }; then
      SELF_UPGRADE=minor
    fi
  fi
fi
```

**`SELF_UPGRADE=skip`:** print nothing more here and continue with the rest of
the upgrade (Step 1 onward) — the project's hooks, agents, rules and config are
still reconciled against the dev checkout's templates; only the launcher
self-upgrade is skipped, and the line above says so.

**`SELF_UPGRADE=major`** (launcher missing, or `$LATEST_MAJOR > $INSTALLED_MAJOR`):

The installer must replace the binary on a major upgrade. Print the installer command for the scope resolved in 0y. Substitute only the numeric release triple validated in 0b for `{LATEST_VERSION}` in both the URL and the payload pin. Include `--project` before `--ref` if `.edikt/bin/edikt` or `.edikt/current/templates` exists.

```
This is a major upgrade (v{INSTALLED_VERSION} → v{LATEST_VERSION}).
Run the installer to complete the upgrade:

  curl -fsSL https://github.com/diktahq/edikt/releases/download/v{LATEST_VERSION}/install.sh | bash -s -- --ref v{LATEST_VERSION}

Restart Claude Code and re-run /edikt:upgrade to apply project changes.
```

Remove the Step 0 marker and stop before Step 1. Leave project files untouched.

#### 0e. Minor-version bump: delegate to launcher

**`SELF_UPGRADE=minor`** (same major, `$LATEST_VERSION` differs from `$INSTALLED_VERSION`):

```bash
# Each fenced block runs in its own shell: resolve the launcher here (the 0y order), do not rely on 0y's variable.
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" upgrade --yes
```

If the launcher upgrade fails (non-zero exit), report the error and stop. Do not proceed to Step 1 until the launcher upgrade succeeds.

Then run `version --check` again, as the 0y-ter block does (the same block, resolving the launcher itself): the self-upgrade just activated a new payload, which can be newer than the binary that activated it. Non-zero: stop with the same message and remedy as 0y-ter, before Step 1.

**`SELF_UPGRADE=none`:** the launcher is current; proceed to Step 1.

#### 0f. Post-launcher-upgrade summary

After a successful `edikt upgrade --yes`, print:

```
Launcher upgrade complete: v{INSTALLED_VERSION} → v{LATEST_VERSION}
```

Suggest verification: `Run edikt doctor to verify the installation.`

Then proceed to Step 1 to apply project-level changes.

---

### 1. Check Prerequisites

Read `.edikt/config.yaml`. If not found:
```
No edikt config found. Run /edikt:init to set up this project.
```

An existing project is not opted in to Codex hooks by upgrade: preserve
`codex.hooks.enabled` when present and leave it absent otherwise (default false).
To opt in explicitly, use `/edikt:config set codex.hooks.enabled true`; Codex
will show a folder-trust prompt and a hook-trust prompt. Never grant trust or
write the Codex home on the user's behalf.

When the config has no `review:` block, follow
`commands/_shared-review-interview.md` once, including an otherwise already-current
install. Show named detection signals and ask both mode questions. Default to
pre-selecting `standard` for human mode even without signals, and `off` for loop
mode unless a named loop signal recommends `standard`. Detection only
pre-selects; write the two answers only after owner confirmation. When unanswered,
write nothing and print the shared fallback line. Never call set-mode on the
owner's behalf. Existing review blocks are preserved without a repeated interview.

Check that `$EDIKT_TEMPLATES` (resolved in §0y-bis) is non-empty and the directory it points to exists. If not:
```
edikt templates not found. Re-install edikt:
  curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash
```

Repeat the version read in 0a now, including on an offline run. If it reports `unknown`, remove the marker and stop before updating the project pin. Use the resulting version without a leading `v` as INSTALLED_VERSION. Read the project pin separately:
```bash
grep '^edikt_version:' .edikt/config.yaml | awk '{print $(2)}' | tr -d '"'
```

Use this output as PROJECT_VERSION.

Show at the top of the output:
```
Installed edikt: {INSTALLED_VERSION}
Project edikt:   {PROJECT_VERSION}
```

**There is no early stop.** Matching versions and a quiet Step 2 do not cover
Step 5 or Step 6. Continue through the summary and maintenance preview, even
on an already-pinned project. Ask for confirmation only when there is work
to apply; otherwise proceed to the final reports without writing the pin. Only the final
result at the end of Step 6 may show this message, when every pass was evaluated
and there were no changes, outstanding work, warnings or unmeasured controls:
```
✅ Already up to date (edikt {INSTALLED_VERSION}) — nothing to upgrade.
```

<!-- contract-report:upgrade-step1-stop:start -->
Continue to Step 2 and run both Step 2c contract calls on every run. At the final result, when the message above prints, print the two saved labelled `Extraction contract (` lines, verbatim, beneath it, followed by the fixed line Step 3 prints when either call's exit was not 0. "Nothing to upgrade" is about files; it is never a statement about the extraction contract, so the report is not skipped on an already-current run.
<!-- contract-report:upgrade-step1-stop:end -->

If INSTALLED_VERSION != PROJECT_VERSION, always proceed with the upgrade — the version difference alone is reason enough.

Track this run's results across tool calls: initialize `UPGRADE_CHANGED=0`,
`UPGRADE_NOTES=0`, and `UPGRADE_FAILED=0`. Set `UPGRADE_CHANGED=1` whenever a
pass writes or removes something (including Step 1.5 and Step 2's inline writes).
Set `UPGRADE_NOTES=1` for an advisory, a hand-off, skipped work or an unmeasured
control. Set `UPGRADE_FAILED=1` for failed work, and carry its named remedy into
the final summary. Restore these values when starting a fresh shell; a subshell
losing a variable is never evidence of a no-op.

### 1.5. Sidecar Migration Check — lift hand-off, then v3

An artifact needs migrating when its `.md` still carries an in-body `[edikt:directives:start]: # … [edikt:directives:end]: #` block, or when the sidecar beside it is still `schema_version: 1`. That is a fact about the file, never about a version pair, so this check runs on every `/edikt:upgrade`, whatever the source version. It runs BEFORE Step 2 so the rest of the upgrade operates on a current-shaped project.

Run the lift scanner first. When its plan lists anything, hand off to `/edikt:migrate` and skip directly to Step 2 without migrating. Otherwise preview and perform the v3 migration below, even on an already-v3 corpus: the command cannot infer the schema from output.

#### 1.5a. The scanner — and its exit code is the control

`migrate lift --dry-run` plans both halves of a migration in one pass: artifacts that still carry an in-body block and need a sidecar, and sidecars still at schema_version 1 that need converting. The control here is whether that check RAN, and only the exit code says so (exit code is the only contract; output is shown, never parsed). Before this shape, `SCHEMA_STALE` was grepped out of the dry-run's text with `|| echo 0` — on a binary that predates `migrate lift` the grep matched nothing, the check "computed" 0 and printed "Schema is current" without having run: a can't-fail control (D41 (b)).

```bash
# edikt-test-block: schema-currency-check
# Input: none carried (the launcher is resolved in the block). Output: SCHEMA_CHECKED (1 = the dry-run ran; 0 = it did not, RED).
# Each fenced block runs in its own shell: resolve the launcher here (the 0y order), do not rely on 0y's variable.
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
SCHEMA_CHECKED=0
if EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" migrate lift --dry-run; then
  SCHEMA_RC=0
else
  SCHEMA_RC=$?
fi
if [ "$SCHEMA_RC" -eq 0 ]; then
  SCHEMA_CHECKED=1
else
  printf '%s\n' "🔴 schema currency was not checked: '$EDIKT_BIN migrate lift --dry-run' exited $SCHEMA_RC — rebuild or upgrade the binary (a binary without 'migrate lift' predates the sidecar lifter)"
fi
```

Read the outcome from `SCHEMA_CHECKED`, never from the plan's wording:

- **`SCHEMA_CHECKED=1`** — the dry-run ran and its plan is printed above, verbatim. If the plan lists anything to lift or to convert, print the hand-off screen and continue with Step 2; the migration is the user's next command, not this one's next step:
  ```
  ⬆  Migration — {n} artifact(s) carry a legacy in-body block or a v1 sidecar

     This upgrade does not migrate them. Nothing was changed.
     Next: /edikt:migrate   (the plan above; lift → verify → recompile, with the dry-run gate)

     Until then, /edikt:gov:compile refuses per artifact on the blocks it finds, and doctor reports them.
  ```
  If the plan lists nothing, continue to 1.5b unconditionally. Read the printed plan as text; do not grep it or derive a schema version from it.
- **`SCHEMA_CHECKED=0`** — the check did not run. This is RED: report it as printed, carry it into the Step 6 summary as an unmeasured control, and do not print "Schema is current" or "nothing to migrate" — nothing was measured. Continue with the rest of the upgrade; the remedy is the binary, not this project.

#### 1.5b. Preview v3, migrate, and resolve the report

Only enter here after the lift dry-run ran and its printed plan lists nothing to
lift. Do not branch on schema version or parse report text for shell control.
Run the following as one Bash call, with `EDIKT_BIN` resolved as in §0y; it needs
no shell state from the lift scanner. The preview prints its report verbatim.
First prove that the binary has this verb: the stray positional argument below
must exit 2 (the verb's `NoArgs` contract). A binary without `to-v3` exits 1;
that is not a migration report. The probe does not read or change the corpus.
Only after that capability check does preview exit 0 or 1 mean it ran,
including informational `excluded <id> <path>` lines; any other exit is red
and stops the upgrade before migration. Before applying,
show the user the proposed scope: ids, counters, and manual-directive objects;
existing text and approvals survive. A v3 corpus is a no-op.

```bash
# edikt-test-block: v3-migration-check
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
# Input: EDIKT_BIN. Probe, preview and apply stay in this single shell call.
V3_CHECKED=0
if EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" migrate to-v3 edikt-upgrade-capability-probe >/dev/null 2>&1; then
  V3_PROBE_RC=0
else
  V3_PROBE_RC=$?
fi
if [ "$V3_PROBE_RC" -ne 2 ]; then
  printf '%s\n' "🔴 v3 migration was not checked: capability probe exited $V3_PROBE_RC — rebuild or upgrade the binary, then re-run /edikt:upgrade"
  exit 1
fi
if EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" migrate to-v3 --dry-run; then
  V3_RC=0
else
  V3_RC=$?
fi
case "$V3_RC" in
  0|1) : ;;
  *) printf '%s\n' "🔴 v3 migration was not checked: dry-run exited $V3_RC — stop this upgrade"; exit "$V3_RC" ;;
esac
printf '%s\n' 'Migration scope: ids, counters, and manual-directive objects; existing text and approvals survive.'
if EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" migrate to-v3; then
  V3_MIGRATE_RC=0
else
  V3_MIGRATE_RC=$?
fi
case "$V3_MIGRATE_RC" in
  0|1) V3_CHECKED=1 ;;
  *) printf '%s\n' "🔴 v3 migration failed: exit $V3_MIGRATE_RC — stop this upgrade"; exit "$V3_MIGRATE_RC" ;;
esac
```

On a real-migration exit other than 0 or 1, stop. Otherwise keep the report
for Step 6. Show each record path, rule id and case now, but queue all remediation
until Step 6 records the confirmed version. Do not invoke `gov check-rules`,
`gov compile`, `/edikt:gov:reextract`, or any per-artifact compile here: their
`gov`, `phasea` and `util` calls are gated on an older pin. The migration verbs
above are exempt; their success does not raise the project's pin.

Keep the migration diff reviewable as its own commit; rollback is
`git revert <migration-commit>`. No owner approval is implied by a report.

### 2. Detect What Needs Upgrading

Run all checks in parallel and collect findings.

#### 2a. Hooks check

Read `.claude/settings.json`. Read `$EDIKT_TEMPLATES/settings.json.tmpl`.

For each hook type, check two things: (1) is the content correct, and (2) is it using the modern `.sh` script reference format?

**Pre-flight: the mechanical repairs — the project's file unprompted, the user's only on consent.** An unsubstituted `${EDIKT_HOOK_DIR}` in a hook command (the host's shell expands it to the empty string, so every hook fails with `No such file or directory`), a `statusLine` object without `type` (Claude Code refuses to load the whole file), and the rejected permission values `defaultMode: "askBeforeAllow"`, `WebFetch(http://**)` in `deny` and `WebFetch(https://**)` in `allow` are repaired in place by the tier-2 verb. The mode becomes `default` and only those exact WebFetch entries are removed; other values and entries stay intact.

Two settings files can carry them, and the verb acts on exactly one per call: `--repair --project` on this project's `.claude/settings.json` (the file this section reads and `edikt doctor` checks), plain `--repair` on the user-scope file. Running plain `--repair` here — as this step once did — repaired, or refused on, a file other than the one the finding was about, and edited user-scope settings without asking.

First resolve the user-scope settings file. It is commonly a symlink into a dotfiles checkout, so it is resolved through the link; its root is the ACTIVE profile — `CLAUDE_HOME`, then `CLAUDE_CONFIG_DIR` (Claude Code's own profile selector), then `$HOME/.claude` — and the expression is byte-identical to `install.sh`'s:

```bash
# edikt-test-block: user-settings-path
CLAUDE_ROOT="${CLAUDE_HOME:-${CLAUDE_CONFIG_DIR:-${HOME}/.claude}}"
USER_SETTINGS="$(readlink -f "$CLAUDE_ROOT/settings.json" 2>/dev/null || printf '%s\n' "$CLAUDE_ROOT/settings.json")"
```

Then define the hook dir and run the project repair. `HOOK_DIR` is the PORTABLE form: `.claude/settings.json` is committed, so it never carries one machine's home or checkout path — the host's shell expands the token at hook-fire time (`edikt install settings` accepts exactly these anchors besides an absolute path):

```bash
# edikt-test-block: settings-preflight-repair
# Input: none carried (the launcher and the user-scope path are resolved in the block). Output: HOOK_DIR, USER_SCOPE_MEASURED, USER_SCOPE_DEFECT (1 = the user-scope file has a defect the repair would fix); all are printed at the end.
# Each fenced block runs in its own shell: resolve the launcher here (the 0y order), do not rely on 0y's variable.
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
if [ -z "${USER_SETTINGS:-}" ]; then
  CLAUDE_ROOT="${CLAUDE_HOME:-${CLAUDE_CONFIG_DIR:-${HOME}/.claude}}"
  USER_SETTINGS="$(readlink -f "$CLAUDE_ROOT/settings.json" 2>/dev/null || echo "$CLAUDE_ROOT/settings.json")"
fi
if [ -d .edikt/hooks ]; then
  HOOK_DIR='"$CLAUDE_PROJECT_DIR"/.edikt/hooks'   # project-mode install: the hooks ship inside the project
else
  HOOK_DIR='$HOME/.edikt/hooks'                    # global install: the hooks live in the user's edikt home
fi
# 1. This project's own settings file. Unprompted: a mechanical fix of a silent error in a file the project owns.
if [ -f .claude/settings.json ]; then
  if EDIKT_HOOK_DIR="$HOOK_DIR" "$EDIKT_BIN" install settings --repair --project; then
    PROJECT_SETTINGS_REPAIR_FAILED=0
  else
    PROJECT_SETTINGS_REPAIR_RC=$?
    PROJECT_SETTINGS_REPAIR_FAILED=1
    UPGRADE_FAILED=1
    echo "Project settings repair still owed (exit $PROJECT_SETTINGS_REPAIR_RC); preserve the diagnostic above."
  fi
fi
# 2. The user-scope file: DETECT only. The verb is the detector, run on a copy, so "has a defect"
#    means exactly "the repair would change it" — nothing here re-derives what a defect is.
USER_SCOPE_DEFECT=0
USER_SCOPE_MEASURED=0
if [ -f "$USER_SETTINGS" ]; then
  PROBE_ERROR=""
  if PROBE="$(mktemp -d 2>&1)"; then
    if PROBE_ERROR="$(cp "$USER_SETTINGS" "$PROBE/settings.json" 2>&1)"; then
      if PROBE_ERROR="$(CLAUDE_HOME="$PROBE" EDIKT_HOME="$PROBE" EDIKT_HOOK_DIR='$HOME/.edikt/hooks' "$EDIKT_BIN" install settings --repair 2>&1)"; then
        if PROBE_ERROR="$(cmp "$USER_SETTINGS" "$PROBE/settings.json" 2>&1)"; then
          USER_SCOPE_MEASURED=1
        else
          PROBE_RC=$?
          if [ "$PROBE_RC" -eq 1 ]; then
            USER_SCOPE_MEASURED=1
            USER_SCOPE_DEFECT=1
          fi
        fi
      fi
    fi
    rm -rf "$PROBE"
  else
    PROBE_ERROR="mktemp failed: $PROBE"
  fi
  if [ "$USER_SCOPE_MEASURED" -eq 0 ]; then
    UPGRADE_NOTES=1
    printf 'user-scope settings UNMEASURED: %s\n' "$(printf '%s' "${PROBE_ERROR:-probe failed without diagnostic output}" | tr '\n' ' ')"
  fi
fi
printf 'HOOK_DIR=%s\nUSER_SCOPE_MEASURED=%s\nUSER_SCOPE_DEFECT=%s\nUSER_SETTINGS=%s\n' "$HOOK_DIR" "$USER_SCOPE_MEASURED" "$USER_SCOPE_DEFECT" "$USER_SETTINGS"
```

The project repair prints one `repaired <path>: ...` line per change: hook-dir substitution, added `statusLine.type`, changed `permissions.defaultMode` from `askBeforeAllow` to `default`, or removal of either rejected WebFetch entry. When none applies it prints `<path>: nothing to repair`. Do NOT prompt for it. Keep `HOOK_DIR` for §5: the hook merge runs with it in its environment.

If `PROJECT_SETTINGS_REPAIR_FAILED=1`, read the diagnostic as shown; do not parse binary output for shell control. When the host refused the rename or write with a permission or sandbox error (not a validation error), print this one numbered route from the project root in the user's own terminal, substituting the exact `HOOK_DIR` used above:

```bash
printf "1. From your own terminal:\n   EDIKT_HOOK_DIR='%s' edikt install settings --repair --project\n   edikt doctor\n" "$HOOK_DIR"
```

Never retry the refused write by another route; never edit the file with a script or an editor tool. Skip §5's project settings writes, including the hooks merge, when this repair failed. On a validation error, show that diagnosis instead of the terminal route. Keep `UPGRADE_FAILED=1` and list the project settings repair as **still owed**, not done, in the summary; continue independent checks.

If the probe could not run, carry its `user-scope settings UNMEASURED:` line and `UPGRADE_NOTES=1` into the summary. Do not ask the repair question: no defect was measured. An absent user file has no subject and stays silent.

On `USER_SCOPE_MEASURED=1` and `USER_SCOPE_DEFECT=1` the user-scope file is broken too, but it is the user's, outside this repository, and shared by every project on the machine — ASK before touching it; upgrade never edits user-scope settings silently:

<!-- stop: repair-user-scope-settings -->
```
Your user-scope settings file {USER_SETTINGS} carries an unsubstituted ${EDIKT_HOOK_DIR}, a statusLine without type, or rejected permission values (defaultMode: "askBeforeAllow", WebFetch(http://**) in deny, WebFetch(https://**) in allow) — Claude Code fails the affected hooks, refuses to load the file, or skips the rejected values.
Repair it in place (substitute the hook dir, add statusLine.type, change askBeforeAllow to default, and remove only those exact WebFetch entries as applicable)? [y/N]:
```

On `y`, run `EDIKT_HOOK_DIR='$HOME/.edikt/hooks' "$EDIKT_BIN" install settings --repair` (repeat the 0y resolution in the same call) and report its line. On anything else — including no human to answer, which takes the safe side — print `user-scope settings left as-is — edikt doctor reports the defect` and continue; never repair the user's file silently. `edikt doctor` detects the hook-placeholder and missing-statusLine-type defects in either file and names the verb for the file it flagged (`--repair --project` or `--repair`); doctor itself stays read-only.

**Content checks — per hook TYPE, whether it exists at all:**
- `SessionStart`: command should reference `session-start.sh` in edikt's hook dir — `$HOME/.edikt/hooks/`, `"$CLAUDE_PROJECT_DIR"/.edikt/hooks/`, the unquoted or `"$HOME"`-quoted token, or the expanded absolute path all count as the same dir — if not → outdated
- `PreToolUse`: must be present with `Write|Edit` matcher — if missing → missing
- `PostToolUse`: must be present with `Write|Edit` matcher — if missing → missing
- `Stop`: must be type:command referencing `stop-hook.sh` in edikt's hook dir (any of the spellings above) — if type:prompt or inline → outdated
- `UserPromptSubmit`: must be present — if missing → missing (v4: injects active plan phase)
- `PostCompact`: must be present — if missing → missing (v4: re-injects context after compaction)
- `SubagentStop`: must be present — if missing → missing (v4: logs agent activity + quality gates)
- `InstructionsLoaded`: must be present — if missing → missing (v4: logs rule pack loading)

**Content checks — per hook script BASENAME, even when the type already exists.** Type presence alone does not mean the type is current: a project's `PreToolUse`/`PostToolUse` typically predate a release that added a new script *within* an already-present type, and a type-level check alone reports nothing to do while the new script never installs — this is exactly what happened on a real downstream 0.7.1 upgrade: `verify-gate.sh` and both `inject-directives-{pre,post}.sh` never installed because `PreToolUse`/`PostToolUse` already existed, and `doctor` then pointed back at this same upgrade command as the (non-working) remedy. For every hook type present in `$EDIKT_TEMPLATES/settings.json.tmpl`, collect the set of command basenames the template registers for that type (across every matcher/`if` group within it) and the set actually present in `.claude/settings.json` for that type (same). Any template basename absent from the installed set → outdated (missing entry), even though the type itself is present.

For each outdated or missing hook, note what changed in plain English:
- "PostToolUse: missing (auto-formats files after edits)"
- "PreToolUse: missing entry `pre-tool-use.sh` (managed-region guard) — type already present, this script was never added"
- "PostToolUse: missing entry `post-tool-use.sh` (post-write governance processing) — type already present, this script was never added"
- "UserPromptSubmit: missing (v4 — injects active plan phase into every prompt)"
- "PostCompact: missing (v4 — re-injects plan + invariants after compaction)"
- "SubagentStop: missing (v4 — logs agent activity, quality gates)"
- "InstructionsLoaded: missing (v4 — logs which rule packs load)"

#### 2b. CLAUDE.md — content-currency check, provenance-first (ADR-067)  edikt-guard:allow

**Resolve which file to examine first (SR-004).** The managed block is not
always at the repository root — a project bootstrapped a different way keeps
it at `.claude/CLAUDE.md` instead, and this repository is exactly such a
project. Check each candidate in order and use the first one that actually
carries an edikt sentinel (either syntax); reading the repo-root path
unconditionally reports `SENTINEL=none` for a project whose block lives
elsewhere, which this step's own next line used to call a *"benign skip"* —
true for a project that has no block, false for one whose block is just not
at the path this step assumed:

```bash
# edikt-test-block: managed-block-resolution
# Input: none (reads the working tree). Output: CLAUDE_MD_PATH, SENTINEL,
# UPGRADE_NOTES=1 on refusal. No file or provenance write occurs here.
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
CLAUDE_MD_PATH=""
SENTINEL="none"
CLAUDE_MD_SAVED_ERROR=""
for cand in "CLAUDE.md" ".claude/CLAUDE.md"; do
  if [ -e "$cand" ] || [ -L "$cand" ]; then
    if ! claude_md_resolve "$cand" existing; then
      CLAUDE_MD_SAVED_ERROR="$cand — $CLAUDE_MD_ERROR; fix the path inside the project and rerun /edikt:upgrade"
      continue
    fi
    if grep -qF '[edikt:start]' "$CLAUDE_MD_PATH" 2>/dev/null; then
      SENTINEL="new"; break
    elif grep -qF '<!-- edikt:start' "$CLAUDE_MD_PATH" 2>/dev/null; then
      SENTINEL="old"; break
    fi
    CLAUDE_MD_PATH=""
  fi
done
if [ -z "$CLAUDE_MD_PATH" ] && [ -n "$CLAUDE_MD_SAVED_ERROR" ]; then
  printf '%s\n' "$CLAUDE_MD_SAVED_ERROR"
  SENTINEL="refused"; UPGRADE_NOTES=1
fi
if [ -n "$CLAUDE_MD_PATH" ] && [ "$CLAUDE_MD_LINK" = 1 ]; then
  claude_md_note=""
  if [ "$CLAUDE_MD_PATH" = AGENTS.md ]; then claude_md_note="; both blocks live in AGENTS.md"; fi
  printf '%s\n' "$cand is a symlink to $CLAUDE_MD_PATH: editing $CLAUDE_MD_PATH$claude_md_note"
fi
```

Resolve before editing: the block above follows symlinks to a regular file
inside the physical project root and validates the resolved path. A refusal
(`SENTINEL=refused`) skips all remaining work in §2b, including provenance
writes, and carries `UPGRADE_NOTES=1` into the summary. Both managed blocks
may safely live in `AGENTS.md`; no prompt is needed.

From here on, every Read, every `Edit` and every provenance record in this step uses
`$CLAUDE_MD_PATH`, never the literal `CLAUDE.md` — the rest of this section
says "CLAUDE.md" as the name of the artifact, not as a hardcoded path.

- No edikt block found in any candidate (`SENTINEL=none`) → skip. `/edikt:init` installs the block; upgrade never creates one from nothing. This is the genuine negative — a project with no block anywhere — not a project whose block this step failed to look for.
- Old HTML comment sentinels found (`SENTINEL=old`) → run **Sentinel Syntax Migration** below first, on `$CLAUDE_MD_PATH`, then continue into the content-currency check on the now-migrated file. A syntax migration says nothing about whether the *content* underneath was ever current — it falls through to the Bootstrap Reconciliation branch below exactly like any other syntax-current, provenance-absent block.
- New visible sentinels found (`SENTINEL=new`) → continue directly into the content-currency check below, on `$CLAUDE_MD_PATH`.

**Why this replaces a syntax-only check.** The prior version of this step tested only which sentinel *syntax* was present — a project migrated to the new syntax at some point in the past reported up to date forever, with no comparison against `$EDIKT_TEMPLATES/CLAUDE.md.tmpl`'s actual content. Confirmed live: this repo's own `CLAUDE.md` carried new syntax with its Intent → Command table 17 rows behind the shipping template, undetected by every upgrade run before this one (ADR-067).  edikt-guard:allow

**Sentinel Syntax Migration** (only when `SENTINEL=old`, runs before anything below):

- Replace `<!-- edikt:start — managed by edikt, do not edit manually -->` → `[edikt:start]: # managed by edikt — do not edit this block manually`
- Replace `<!-- edikt:start -->` (short form, if present) → `[edikt:start]: # managed by edikt — do not edit this block manually`
- Replace `<!-- edikt:end -->` → `[edikt:end]: #`

Leave all content between the sentinels untouched by this step. Report: `"CLAUDE.md — migrated to new sentinel syntax"`.

**The `{{var}}` split (ADR-067) — the only table that needs to change if `CLAUDE.md.tmpl` gains a new slot:**  edikt-guard:allow

```
config-derived — recomputed from .edikt/config.yaml on every run, never carried forward:
  {{project_context_path}} = config.paths['project-context']
  {{plans_path}}           = config.paths['plans']
  {{specs_path}}           = config.paths['specs']

opaque — extracted from the installed block and carried forward verbatim when readable;
         on an explicit replace only, unreadable values are regenerated as /edikt:init produces them:
  {{project_summary}}
  {{build_command}}
  {{test_command}}
  {{lint_command}}
  {{commit_convention_block}}
```

A `{{var}}` slot appearing in the template but not in either list is a gap in this table, not a silent default — stop and report it rather than guessing which bucket it belongs in.

**`detemplate(installed_block, template)` → `{var: value}` or `FAIL`.** Split `template` on every `{{var}}` occurrence into alternating literal/placeholder segments. Require each literal segment to appear in `installed_block`, in order, verbatim (config-derived vars' surrounding text still counts as literal for this purpose — only the `{{...}}` slots themselves are gaps). If every literal segment matches in order, return the text captured in each gap as that var's current value. If any literal segment cannot be located in order, return `FAIL` — either the user hand-edited structural (non-var) content, or the template's own literal wording changed in a way this operation cannot attribute to a specific var. **This is a whole-document, all-or-nothing match — use it only for the safe-replace-vs-three-way DECISION (Step 5) and the bootstrap already-current check below, never for carrying values forward into a write.** Any single structural drift anywhere in the template — including an ordinary, benign one, like a new Intent → Command table row landing three sections away from `{{project_summary}}` — fails the whole match and should: that is exactly the signal Step 5 exists to catch.

**`detemplate_lenient(installed_block, template)` → `{var: value}` (partial, never fails).** Used for best-effort carry-forward on an `r` (replace) resolution in both prompts below, and for their display diffs — never for a decision. Extract each var independently using its own immediate surrounding literal text, preserving the captured value verbatim. Missing or ambiguous anchors make only that var unreadable. Try the stored template first when available, then the current template for values still unreadable. A structural change elsewhere must not blank an unrelated opaque value. Display diffs may leave raw tokens for unreadable values; a replacement must complete them using init's generation procedure below.

**`render(template, opaque_values)` → text.** Substitute each config-derived var from the CURRENT `.edikt/config.yaml` — never from `opaque_values`, even if a value happens to be present there. Substitute each opaque var from `opaque_values[var]` if present (from either extractor, depending on caller). Only a display diff may leave a raw token; before a prompted replacement, generate each missing opaque value as `/edikt:init` fills that slot from project config and codebase evidence. Do not invoke init or reset other files. If generation cannot complete, keep the block and report the missing value; never write unresolved tokens.

**The managed block's bytes (one definition; `/edikt:init` writes the same record and uses it too).** In this section `installed_block`, `new_block` and every "block" mean the bytes from the `[edikt:start]` line through the `[edikt:end]: #` line inclusive, with no trailing newline. `render` returns text in that form (a trailing newline of the template file is dropped), so `render(...) == installed_block` is a byte comparison of like with like. The record's `managed_hash` is the `sha256` of exactly those bytes, and its `template_hash` is the `md5` of the raw template file.

**The migration bypass, and why it's a file, not an env var.** INV-005's guard blocks any Edit/Write whose byte range overlaps CLAUDE.md's managed region unless an allowlisted bypass is present. `EDIKT_MIGRATION_IN_PROGRESS=1` is `edikt upgrade`'s own bypass, set inside its own Go process for its own direct `os.WriteFile` calls — writes that never cross `PreToolUse` at all. This command's writes go through Claude Code's own `Edit` tool instead, a different path: each `Bash` tool call is a fresh subshell, so an `export` in one call is invisible to the separate hook subprocess spawned for a later `Edit` call — an env var set that way is never actually reachable. Bracket every Edit into the managed region with the file-based signal instead, which survives across tool calls because it's real filesystem state:  edikt-guard:allow

```bash
mkdir -p .edikt/state && touch .edikt/state/.migration-in-progress
# ... issue the Edit(s) into $CLAUDE_MD_PATH's managed region ...
rm -f .edikt/state/.migration-in-progress
```

Every "under `EDIKT_MIGRATION_IN_PROGRESS=1`" instruction below means this bracket, not a literal env var export.

**Follow the control flow exactly — do not paraphrase or reorder the branches**, matching §2c's own instruction for the identical reason (this is the same class of algorithm, adapted).

```
# Step 1 — read stored provenance (out-of-band, keyed by project root)
record = read_json("~/.edikt/state/claude-md-managed.json").get(project_root)

# Step 2 — bootstrap: no record for this project
if record is None:
  emit_event "upgrade_claude_md_path" { path: "bootstrap_no_record" }
  run Bootstrap Reconciliation (below)
  continue

# Step 3 — current template hash (raw bytes, pre-substitution — same rule as §2c)
current_template_hash = md5_raw($EDIKT_TEMPLATES/CLAUDE.md.tmpl)

# Step 4 — fast preserve
if record.template_hash == current_template_hash:
  emit_event "upgrade_claude_md_path" { path: "fast_preserve" }
  report "   ✓ CLAUDE.md — managed block unchanged (preserved)"
  continue

# Step 5 — extract against the STORED template
stored_template = reconstruct_template_at(record.template_hash)
  # Same lookup order as §2c Step 5: ~/.edikt/versions/<template_version>/templates/
  # CLAUDE.md.tmpl, else ~/.edikt/cache/template-by-hash/{hash}.md, else None.
  # No git-show fallback — same reasoning as §2c: the edikt source repo is not
  # guaranteed present after a normal user install.

if stored_template is None:
  run Bootstrap Reconciliation (below), noting "stored template unrecoverable"
  continue

opaque_values = detemplate(installed_block, stored_template)

if opaque_values is FAIL:
  emit_event "upgrade_claude_md_path" { path: "threeway_prompt" }
  run Three-Way Diff Prompt (below)
  continue

# Step 6 — safe replace: structural content was never hand-edited
new_block = render(current_template, opaque_values)
Edit $CLAUDE_MD_PATH, replacing only the byte range between [edikt:start] and [edikt:end]
  inclusive, with EDIKT_MIGRATION_IN_PROGRESS=1 set (the INV-005 bypass edikt upgrade already uses).  edikt-guard:allow
write_record(project_root, claude_md_path=CLAUDE_MD_PATH, template_hash=current_template_hash,
             template_version=CURRENT_EDIKT_VERSION, managed_hash=sha256(new_block))
emit_event "upgrade_claude_md_path" { path: "resynth_safe_replace" }
report "   ⬆ CLAUDE.md — managed block updated (no user edits detected)"
```

**Bootstrap Reconciliation** (no record, or a record whose stored template is unrecoverable). There is nothing to diff the installed block against except the one template that exists right now:

```
opaque_values = detemplate(installed_block, current_template)

if opaque_values is not FAIL AND render(current_template, opaque_values) == installed_block:
  # Already byte-identical to what the current template produces with its own
  # extracted opaque values — genuinely current, just never recorded. Seed silently.
  write_record(project_root, claude_md_path=CLAUDE_MD_PATH, template_hash=current_template_hash,
               template_version=CURRENT_EDIKT_VERSION, managed_hash=sha256(installed_block))
  emit_event "upgrade_claude_md_path" { path: "bootstrap_already_current" }
  report "   ✓ CLAUDE.md — managed block already current (provenance seeded)"
  return
```

**Prior-template check (runs before the prompt below; mirrors §2c's check for agents).** A block that no human ever edited can still fail the strict match above: it was written by an earlier release's template, and the current template has text it lacks. Projects set up by `/edikt:init` before init wrote a record are all in this state. Prompting here would be wrong twice over: nothing is in doubt, and with no human to answer the prompt takes `k`, so the project would never receive the update. For each earlier shipped template at `<edikt root>/versions/*/templates/CLAUDE.md.tmpl` (the edikt root resolved as in §0y-bis: `$_edikt_root_g`, or the project-mode root when `.edikt/current/templates` exists; skip the version being installed):

```
for prior_template in <edikt root>/versions/*/templates/CLAUDE.md.tmpl (skip the current version):
  extracted = detemplate(installed_block, prior_template)
  if extracted is not FAIL AND render(prior_template, extracted) == installed_block:
    # The installed block equals, byte for byte, what that release's template
    # produces from its own values: it is an unedited earlier template.
    # Treat it as the safe-replace case (Step 6), with no prompt.
    new_block = render(current_template, extracted)   # opaque values carried from the
                                                      # extraction, config-derived values
                                                      # from the current config
    Edit $CLAUDE_MD_PATH's block to new_block under the migration marker bracket above.
    write_record(project_root, claude_md_path=CLAUDE_MD_PATH, template_hash=current_template_hash,
                 template_version=CURRENT_EDIKT_VERSION, managed_hash=sha256(new_block))
    emit_event "upgrade_claude_md_path" { path: "bootstrap_prior_template_match" }
    report "   ⬆ CLAUDE.md — managed block updated (it matched the <version> template unedited)"
    return
```

`<version>` is the directory name under `versions/`. The comparison is an exact render match, never a similarity score: one changed byte, in the template's own text or in an opaque value that no longer round-trips, is a mismatch. If no earlier template matches, including when none remain on disk (retention is not guaranteed, see `edikt prune`), fall through to the prompt below and keep its safe default. Absence of a match means "unknown", never "edited": the block may come from a release this machine no longer has, or a config path may have changed since it was written, and either way the check has proved nothing in either direction.

<!-- stop: managed-block-no-provenance -->
Otherwise, ask via `AskUserQuestion`, showing installed vs. `render(current_template, detemplate_lenient(installed_block, current_template))` — the lenient extractor, not the strict `opaque_values` computed above (which may be `FAIL`). Offer exactly two choices, replace or keep. With no human to answer, take the safe side — `k` (keep): no file change, no record written, and the question is recorded as answered by default rather than given. Set `UPGRADE_NOTES=1` and include `CLAUDE.md — kept (no human to answer)` in the final summary.

```
CLAUDE.md's managed block has no recorded provenance (first run under this check, or
an upgrade from before it existed) — currency can't be proven either way.

  [r] Replace — save the old block first, then use the current template;
                carry readable opaque values and regenerate unreadable ones as init does
  [k] Keep    — leave the block and provenance unchanged

Choice [r/k]:
```

| Choice | Action |
| ------ | ------ |
| `r` | Run **Save, then replace** below. |
| `k` | Touch no byte of `$CLAUDE_MD_PATH` or the provenance record. Report kept in the summary and set `UPGRADE_NOTES=1`. |

Emit `upgrade_claude_md_bootstrap_resolved { resolution: "r" | "k" }`.

**Three-Way Diff Prompt** (comparison only, scoped to the CLAUDE.md block's byte range):

```bash
DIFF_PROBE="$(mktemp -d 2>&1)" || { printf 'managed-block diff UNMEASURED: %s\n' "$DIFF_PROBE"; exit 1; }
STORED="$DIFF_PROBE/stored"; RESYNTH="$DIFF_PROBE/current"; INSTALLED="$DIFF_PROBE/installed"
if ! { printf '%s' "$stored_render" > "$STORED" &&
       printf '%s' "$current_render" > "$RESYNTH" &&
       printf '%s' "$installed_block" > "$INSTALLED"; }; then
  echo 'managed-block diff UNMEASURED: could not materialize comparison inputs'
  rm -rf "$DIFF_PROBE"; exit 1
fi

if command -v diff3 >/dev/null 2>&1; then
  diff3 -L "old template" -L "your edits" -L "new template" "$STORED" "$INSTALLED" "$RESYNTH"
else
  echo "── old template ──"          ; cat "$STORED"
  echo "── your edits (installed) ──"; cat "$INSTALLED"
  echo "── new template ──"          ; cat "$RESYNTH"
fi
rm -rf "$DIFF_PROBE"
```

(`$stored_render` / `$current_render` are best-effort: `render` with whatever `detemplate_lenient` extracted against the stored/current template respectively — this prompt is a diff for a human to read, not a value that gets written.)

Offer exactly two choices, replace or keep. With no human to answer, take the safe side — `k` (keep): no file change, no record write, and the question recorded as answered by default rather than given. Set `UPGRADE_NOTES=1` and include `CLAUDE.md — kept (no human to answer)` in the final summary.

<!-- stop: managed-block-template-moved -->
```
CLAUDE.md's managed block — template moved AND its structural content doesn't match
what the stored template would have produced (an Intent → Command table row edited,
reordered, or other non-{{var}} text changed).

  [r] Replace — save the old block first, then use the current template;
                carry readable opaque values and regenerate unreadable ones as init does
  [k] Keep    — leave the block and provenance unchanged

Choice [r/k]:
```

| Choice | Action | `template_hash` written |
| ------ | ------ | ------------------------ |
| `r` | Run **Save, then replace** below. | `current_template_hash`, only after a successful replacement |
| `k` | Touch no byte of the file or provenance record. Report kept and set `UPGRADE_NOTES=1`. | unchanged, no record write |

Emit `upgrade_claude_md_conflict_resolved { resolution: "r" | "k" }`.

**Save, then replace** (shared by both `r` choices; never used by the keep path).
Run these operations in order. Saving is the first write: do not create the migration marker, edit the block, or write provenance before it succeeds.

```
backup_path = ".edikt/state/claude-md-" + utc_date_time + "-" + sha256(installed_block)[:12] + ".md"
  # utc_date_time is generated locally as YYYYMMDDTHHMMSSZ; digest is lowercase hex.
  # Validate these generated components against ^[0-9]{8}T[0-9]{6}Z$ and ^[a-f0-9]{12}$.
try:
  create .edikt/state/ if needed
  exclusively create backup_path and write installed_block's exact bytes; close successfully
  require read_bytes(backup_path) == installed_block
except save_error:
  report "CLAUDE.md — kept: old block save failed: <actual error>"
  UPGRADE_FAILED = 1
  return   # no block edit, no provenance write, no migration marker

carry = detemplate_lenient(installed_block, stored_template) if available else {}
fill only missing carry values with detemplate_lenient(installed_block, current_template)
for each opaque var missing from carry:
  regenerate that value as /edikt:init produces it from project config and codebase evidence
  if unavailable: report kept with the reason; UPGRADE_FAILED = 1; return
new_block = render(current_template, carry)
require all opaque slots resolved before writing
create the migration marker bracket above
try:
  Edit only $CLAUDE_MD_PATH's sentinel-bounded byte range to new_block
  verify the installed block equals new_block, preserving all bytes outside the block
  write_record(project_root, claude_md_path=CLAUDE_MD_PATH, template_hash=current_template_hash,
               template_version=CURRENT_EDIKT_VERSION, managed_hash=sha256(new_block))
finally:
  remove the migration marker, including on refusal or interruption
report "CLAUDE.md — replaced; old block saved at <backup_path>"
```

A failed edit or verification keeps `UPGRADE_FAILED=1`; show the error and saved path. Never claim replacement or advance provenance on a failed write.

#### 2c. Agent check — provenance-first

List files in `.claude/agents/`. For each, check if a matching template exists in `$EDIKT_TEMPLATES/agents/`.

**Reconcile `agents.declined` and `agents.custom` first.** The two keys mean different things. `agents.custom` lists agents the user customised: the file exists and upgrade must not touch it. `agents.declined` lists optional agents the user turned down: no file, and upgrade must not offer them again. 0.9.1 wrote declined agents into `agents.custom`, so repair that before the skip rule below runs:

In Step 2, apply these changes in memory only. If either list changes, set `STEP2_PENDING=1` and include the proposed edits in Step 3. Use only slugs matching `^[a-z][a-z0-9-]*$` in paths.

1. For each optional agent slug in `agents.custom` with NO file at `.claude/agents/{slug}.md`: move it to `agents.declined` (create the key if absent) and remove it from `agents.custom`. Record `— {slug} moved from agents.custom to agents.declined (no agent file; it was declined, not customised)` for the summary, one line per slug. A slug whose file exists stays in `agents.custom`, untouched.
2. For each slug in `agents.declined` WITH a file at `.claude/agents/{slug}.md` (installed by hand or with `/edikt:agents`): the entry is stale. Remove it from `agents.declined`, record `— {slug} removed from agents.declined (the agent is installed now)` for the summary, and treat the file normally in the flow below.

Print the recorded lines in the final summary, so every entry moved to `agents.declined` is reported. If `agents.custom` or `agents.declined` ends up empty, leave the key as `[]` rather than deleting the parent `agents:` block.

**Skip customized agents next.** An agent is customized (and therefore skipped before any hash logic runs) if:
1. It contains `<!-- edikt:custom -->` anywhere in the file, OR
2. It is listed in `.edikt/config.yaml` under `agents.custom`

```yaml
# .edikt/config.yaml
agents:
  custom:
    - dba
    - my-team-reviewer
```

For every remaining agent with a matching template, execute the provenance-first flow below. **Follow the control flow exactly — do not paraphrase or reorder the branches.**

```
for each installed agent at .claude/agents/{slug}.md:
  # Step 1 — read provenance frontmatter
  stored_hash = yaml_frontmatter(installed).get("edikt_template_hash")

  # Step 2 — legacy fallback (pre-v0.6.0 install, no provenance)
  if stored_hash is absent:
    emit_event "upgrade_agent_path" { agent: slug, path: "legacy_classifier_entered" }
    run Legacy Classifier Fallback (see below) — do NOT simplify
    continue

  # Step 3 — compute current template hash (md5 of raw template bytes,
  # matching the init hashing rule — BEFORE substitution and BEFORE
  # stack filtering).
  current_template_hash = md5_raw($EDIKT_TEMPLATES/agents/{slug}.md)

  # Step 4 — fast preserve
  if stored_hash == current_template_hash:
    emit_event "upgrade_agent_path" { agent: slug, path: "fast_preserve" }
    emit_event "upgrade_agent_preserved" {
      agent: slug,
      hash: stored_hash,
      reason: "template unchanged"
    }
    # Template has not moved. Any on-disk difference is a user edit.
    # Do not touch the file.
    report "   ✓ {slug}.md — template unchanged (preserved)"
    continue

  # Step 5 — re-synthesize what init WOULD have produced from the stored
  # template plus the current project config. If the installed file is
  # byte-identical to that re-synthesis, the user never touched it and
  # the new template is safe to apply.
  stored_template = reconstruct_template_at(stored_hash)
  #   Lookup order:
  #     1. ~/.edikt/versions/<edikt_template_version>/templates/agents/{slug}.md
  #        (preferred — written at install time by the versioned layout)
  #     2. cached copy under ~/.edikt/cache/template-by-hash/{stored_hash}.md
  #   If neither is available, fall through to Step 7 (threeway_prompt) using
  #   the current template for both "stored" and "current" columns.
  #
  #   Note: a `git show` fallback is NOT supported. The edikt source repo is
  #   not guaranteed to be present after a normal user install, so any fallback
  #   relying on it would silently fail for most users.

  resynth = apply_stack_filter(
             apply_substitutions(stored_template, config.paths),
             config.stack)

  installed_body = read_file_without_provenance_frontmatter(installed)
  resynth_body   = resynth   # (no provenance frontmatter written yet)

  if installed_body == resynth_body:
    # Step 6 — safe replace. User never edited; template moved forward.
    new_content = apply_stack_filter(
                    apply_substitutions(current_template, config.paths),
                    config.stack)
    write_with_provenance(installed,
      content = new_content,
      edikt_template_hash    = current_template_hash,
      edikt_template_version = CURRENT_EDIKT_VERSION)

    emit_event "upgrade_agent_path" { agent: slug, path: "resynth_safe_replace" }
    emit_event "upgrade_agent_replaced" {
      agent: slug,
      hash_old: stored_hash,
      hash_new: current_template_hash,
      user_accepted: false         # auto-applied, no prompt needed
    }
    report "   ⬆ {slug}.md — template updated (no user edits detected)"
    continue

  # Step 7 — 3-way prompt. User edited AND template moved. Show the user
  # all three sides and let them choose.
  emit_event "upgrade_agent_path" { agent: slug, path: "threeway_prompt" }

  run Three-Way Diff Prompt (see below)
  # Prompt records resolution and performs the selected action.
```

**Three-Way Diff Prompt.**

Write the three bodies to temp files and invoke `diff3` to show a merged view. On systems without `diff3`, print each section separately under clearly labelled headers.

```bash
DIFF_PROBE="$(mktemp -d 2>&1)" || { printf 'agent diff UNMEASURED: %s\n' "$DIFF_PROBE"; exit 1; }
STORED="$DIFF_PROBE/stored"; RESYNTH="$DIFF_PROBE/current"; INSTALLED="$DIFF_PROBE/installed"
if ! { printf '%s\n' "$stored_template_resynth" > "$STORED" &&
       printf '%s\n' "$current_template_resynth" > "$RESYNTH" &&
       cat ".claude/agents/{slug}.md" > "$INSTALLED"; }; then
  echo 'agent diff UNMEASURED: could not materialize comparison inputs'
  rm -rf "$DIFF_PROBE"; exit 1
fi

if command -v diff3 >/dev/null 2>&1; then
  diff3 -L "old template" -L "your edits" -L "new template" \
    "$STORED" "$INSTALLED" "$RESYNTH"
else
  printf '── old template (stored_hash=%s) ──\n' "$stored_hash" ; cat "$STORED"
  echo "── your edits (installed) ──"                  ; cat "$INSTALLED"
  echo "── new template (current) ──"                  ; cat "$RESYNTH"
fi

rm -rf "$DIFF_PROBE"
```

Then prompt. With no human to answer, take the safe side — `s` (skip this
agent): the installed file is left exactly as it is, no template is applied
over local edits, and the question is recorded as answered by default rather
than given.

<!-- stop: agent-template-conflict -->
```
{slug}.md — template moved AND you have local edits.

  [a] Apply new template   — overwrites your edits with the new template
  [k] Keep current         — keep your file; miss this template update
  [m] Merge interactively  — open $EDITOR with conflict markers
  [s] Skip this agent      — decide later; ask again next upgrade

Choice [a/k/m/s]:
```

Record the resolution with `upgrade_agent_conflict_resolved` and perform the action:

| Choice | Action                                                                                                                                                                                               | `upgrade_agent_replaced.user_accepted` |
| ------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------- |
| `a`    | Write `apply_stack_filter(apply_substitutions(current_template))` to the installed path, update `edikt_template_hash` + `edikt_template_version`. Emit `upgrade_agent_replaced` with `user_accepted: true`. | `true`                                 |
| `k`    | Do not modify the file. Emit `upgrade_agent_preserved` with `reason: "user kept edits on moved template"`.                                                                                           | —                                      |
| `m`    | Write a merge file at `.claude/agents/{slug}.md.merge` with `diff3 -m` conflict markers, open `$EDITOR`, and after the editor exits require the user to re-run `/edikt:upgrade`. Do not update frontmatter or the installed file until merge completes cleanly. Emit `upgrade_agent_merge_requested { agent, merge_file, hash_old, hash_new }`. | —                                      |
| `s`    | Exclude from this run. No file change. No frontmatter update.                                                                                                                                        | —                                      |

In every case emit:

```
upgrade_agent_conflict_resolved { agent: slug, resolution: "a" | "k" | "m" | "s" }
```

**Legacy Classifier Fallback (pre-v0.6.0 agents only — the v0.4.3 classification heuristic, preserved).**

The core heuristic below (additions/deletions via line-set comparison, the PURE EXPANSION / PATH SUBSTITUTION / USER DIVERGENCE buckets) is retained verbatim from v0.4.3, commit `d81f6e3`, and is exercised byte-for-byte by `test_upgrade_legacy_agent_uses_classifier`. Do NOT simplify or refactor the heuristic itself. Two things around it are fixed, both real defects found on a downstream upgrade, neither a change to the heuristic's own decision rule: **what gets fed into it** (the template side must be stack-filtered, same as the installed side already is — see the stack-filter step below) and **one guard added before it finalizes USER DIVERGENCE** (the prior-template-match check below). Preserving "exact behavior" means preserving the classification outcome for correctly-fed input, not perpetuating a feed that was wrong.

For each agent that lacks `edikt_template_hash` in its frontmatter and is NOT customized, compare content hashes — NOT modification times:
```bash
# Materialize a stack-filtered copy of the template BEFORE hashing/diffing.
# The raw template on disk still carries every <!-- edikt:stack:... -->
# block; a project's installed file only carries the ones matching its
# configured stack (install already filters before writing it). Comparing
# the raw template against a correctly-filtered install produces a
# constant, spurious divergence on every upgrade for every stack-gated
# agent (backend.md, frontend.md, qa.md each carry several such blocks) —
# this is the same apply_stack_filter(config.stack) the provenance-first
# flow's Step 5/6/7 already runs before every one of its comparisons.
FILTERED_TEMPLATE="$(mktemp 2>&1)" || { printf 'agent classification UNMEASURED: %s\n' "$FILTERED_TEMPLATE"; exit 1; }
if ! apply_stack_filter "$EDIKT_TEMPLATES/agents/{slug}.md" config.stack > "$FILTERED_TEMPLATE"; then
  echo 'agent classification UNMEASURED: could not materialize the stack-filtered template'
  rm -f "$FILTERED_TEMPLATE"; exit 1
fi

template_hash=$(md5 -q "$FILTERED_TEMPLATE" 2>/dev/null || md5sum "$FILTERED_TEMPLATE" 2>/dev/null | awk '{print $(1)}')
installed_hash=$(md5 -q ".claude/agents/{slug}.md" 2>/dev/null || md5sum ".claude/agents/{slug}.md" 2>/dev/null | awk '{print $(1)}')
```

- If customized → skip (note as "custom — skipped")
- If hashes differ → **compute the diff** and classify (see below)
- If hashes match → up to date, remove `$FILTERED_TEMPLATE`

**Classify the diff (for each divergent agent):**

Run `diff -u .claude/agents/{slug}.md "$FILTERED_TEMPLATE"` — installed FIRST, filtered template SECOND — and count:
- **Additions** (lines starting with `+`): content in the template but NOT in the installed file. These are template expansions (new sections, new bullets, new formatters).
- **Deletions** (lines starting with `-`): content in the installed file but NOT in the template. These are either user customizations or content that was removed from the template.
- **Path substitutions**: lines where only a file path differs (e.g., `docs/architecture/decisions/` → `adr/`). Detect by checking if the removed line matches a default path from `$EDIKT_TEMPLATES/.edikt/config.yaml` AND the added line matches the user's configured path in `.edikt/config.yaml`.

Classify into three buckets:
- **PURE EXPANSION**: only additions, no deletions (except trivial whitespace). Safe to apply — the template added content. Write `$FILTERED_TEMPLATE`'s content to the installed path.
- **PATH SUBSTITUTION**: deletions match the user's configured paths. Safe to apply if we re-substitute paths after upgrade. For now: flag as USER DIVERGENCE.
- **USER DIVERGENCE** *(before finalizing this bucket, run the prior-template-match check below — it can reclassify to PURE EXPANSION)*: deletions exist that aren't just path substitutions. The installed file has content the template doesn't — likely user customization. Require explicit confirmation with diff preview.

**Prior-template-match check (runs only when the diff above would otherwise land in USER DIVERGENCE).** The heuristic above cannot tell "this is an older template version, never edited" from "this is a real project customization" — both look identical to it as raw deletions. Before prompting the user to adjudicate a conflict that may not exist: for each version directory under `~/.edikt/versions/*/templates/agents/{slug}.md` (skip the current version, already checked above), materialize `apply_stack_filter(that_version's_template, config.stack)` and compare byte-for-byte against the installed file. If ANY prior version matches, the installed file is an un-edited old template, not a real edit — reclassify as PURE EXPANSION (write `$FILTERED_TEMPLATE`'s content, same as the auto-apply case) instead of prompting. If NO prior version matches (including when no prior versions remain on disk at all — retention is not guaranteed, see `edikt prune`), keep the safe, conservative USER DIVERGENCE default: absence of a match means "we don't know," never "therefore it was edited."

When a legacy classifier run ends with a decision (auto-apply, keep, or skip), emit `upgrade_agent_replaced` / `upgrade_agent_preserved` with the matching fields plus `reason: "legacy_classifier"` (or `reason: "legacy_classifier_prior_template_match"` for a reclassification by the check above, so downstream events.jsonl analysis can distinguish the two) so analysis can distinguish provenance-path resolutions from legacy-path resolutions.

Do NOT touch agents that have no matching template (user-created agents) or that are marked as custom.

**Detect new agents.** List files in `$EDIKT_TEMPLATES/agents/`. For each template, check if a matching file exists in `.claude/agents/`. If a template has no installed counterpart, it's a new agent added in this version.

New agents are classified as **core** or **optional**:

- **Core agents** are installed automatically — they're required for edikt's governance mechanisms to work. The evaluator agents (`evaluator.md`, `evaluator-headless.md`) are core: the plan harness and quality gates depend on them. Note the two are not equivalent artifacts: `evaluator.md` carries frontmatter and is Task-dispatched via `subagent_type: evaluator` (registered in `templates/agents/_registry.yaml`'s `always:` list); `evaluator-headless.md` has no frontmatter and is never Task-dispatched — it is a raw prompt body that hook scripts pipe into `claude -p` directly, so it is correctly absent from `_registry.yaml`. "Core" here means "installed unconditionally," not "registered as a subagent."
- **Optional agents** (all other specialist agents) are offered to the user with a description of what they do. The user chooses which to install. An optional agent whose slug is in `agents.declined` is not offered again (2c has already dropped the stale entries whose file exists).

**The subject set is the REGISTRY, never the project's contents.** `$EDIKT_TEMPLATES/agents/_registry.yaml`
declares an `always:` list — the agents every project gets, because a tier-1
command dispatches them by `subagent_type` and a dispatch to an agent that is
not installed does not fail loudly: the host reports the type as unknown and
the work falls to a general-purpose agent adopting the prompt, so a specialist
review reads as a specialist's without one having run.

Walking what the project HAS can only ever find what is already there, so an
agent the registry declares and the project lacks is unreachable from that
loop and its absence reads as nothing to do. List every missing one, and write
nothing: this step only detects, and the copy happens in Step 5 after the
confirmation.

```bash
ALWAYS="$(awk '/^always:/{f=1;next} /^[a-z_]+:/{f=0} f && /^  - /{print $(2)}' "$EDIKT_TEMPLATES/agents/_registry.yaml")" || { echo 'always-installed agents UNMEASURED: could not read registry' >&2; exit 1; }
[ -n "$ALWAYS" ] || { echo 'always-installed agents UNMEASURED: registry declares no agents' >&2; exit 1; }
AGENT_FAILS=0
AGENT_COUNT=0
AGENT_EXPECTED="$(printf '%s\n' "$ALWAYS" | awk 'END {print NR}')"
# Both shells split unquoted command substitution; no here-document temp file.
for slug in $(printf '%s\n' "$ALWAYS"); do
  AGENT_COUNT=$((AGENT_COUNT+1))
  printf '%s\n' "$slug" | grep -qE '^[A-Za-z0-9._-]+$' || { echo 'invalid registry agent slug' >&2; exit 1; }
  src="$EDIKT_TEMPLATES/agents/$slug.md"
  dst=".claude/agents/$slug.md"
  [ -f "$src" ] || { printf '%s\n' "  ⚠ Agent            $slug declared in the registry but absent from the payload — reinstall edikt"; AGENT_FAILS=$((AGENT_FAILS+1)); continue; }
  if [ ! -f "$dst" ]; then
    printf '%s\n' "  ⬆ Agent            $slug — declared always-installed, missing"
    STEP2_PENDING=1
  fi
done
if [ "$AGENT_COUNT" -ne "$AGENT_EXPECTED" ]; then
  printf 'always-installed agents UNMEASURED: processed %s of %s registry entries\n' "$AGENT_COUNT" "$AGENT_EXPECTED" >&2
  AGENT_FAILS=$((AGENT_FAILS+1))
fi
[ "$AGENT_FAILS" -eq 0 ]
```

Carry the missing slugs to Step 3, which lists each as "will install".
Set `STEP2_PENDING=1` for any missing agent. A failed registry check or a missing template sets `UPGRADE_FAILED=1` and must be reported.

An agent already present is left to the provenance check above. `edikt
doctor` reports the same gap as a 🔴 with the count, so a project that skips
this step still sees it.

```
New agents in v{version}:

  Will install after confirmation (always):
  ⬆ evaluator.md — required by the plan harness

  Available (choose which to add):
  [1] gtm.md — go-to-market strategy review
  [2] mobile.md — mobile platform specialist
  [a] Install all    [s] Skip all    [1,2] Install selected
```

Optional agents that the user no longer wants can be disabled after install:
- Delete `.claude/agents/{slug}.md` to remove
- Add to `agents.declined` in `.edikt/config.yaml` so future upgrades don't offer it again

If the user declines an optional agent, include it in the proposed `agents.declined` edits for Step 5 so future upgrades don't ask again. Do not use `agents.custom` for this: that key means the user customised an installed agent. A slug already in `agents.declined` is not offered. If its file exists, the entry is stale and 2c removes it.

After installing or updating any agent, output: `Note: Agents register at session start — restart Claude Code to dispatch them natively. Until then, commands fall back automatically.`

<!-- contract-report:upgrade-step2c:start -->
**Extraction contract state — reported on every run that reaches the summary, changed or not.** Two extractors matter and they can differ: the one installed in the project now, and the template this version ships. The payload's `sidecar-extractor.md` can be byte-identical to the installed one, and a project's own copy can be custom, preserved or skipped, so a report tied to "the extractor is being replaced" would miss exactly the upgrade that needs it. This runs whenever `sidecar-extractor` is installed in the project or is about to be (it is declared always-installed above), regardless of the classification result, `<!-- edikt:custom -->`, or `agents.custom`. Run these two calls as two separate tool calls, the first and then the second, each plainly on one line. Capture nothing and discard no output, so each tool call shows its line and its exit code. The first reports the extractor installed now:

```bash
EDIKT_INVOKER=/edikt:upgrade "${EDIKT_BIN:-edikt}" doctor --contract-state
```

The second reports this version's template:

```bash
EDIKT_INVOKER=/edikt:upgrade "${EDIKT_BIN:-edikt}" doctor --contract-state --agent-file "$EDIKT_TEMPLATES/agents/sidecar-extractor.md"
```

The line each prints and the exit code its tool call reports are that call's report; note all four for Step 3. `EDIKT_BIN` and `EDIKT_TEMPLATES` are the values resolved in 0y and 0y-bis. A shell that does not carry variables from one call to the next has to be given them again in the same call: prefix the call with the 0y-bis resolution, or substitute the literal path.

For each call separately:

- Exit `0`, `10` or `11`: the printed line is that call's report; carry it to Step 3 verbatim.
- Any other exit (a binary that predates the flag, the version gate, the front door, `SELF_UPGRADE=skip` with an old binary): that call's report is this fixed sentence, whatever the call printed:

```
extraction contract state is UNMEASURED: this binary cannot report it
```

Never omit a report silently, never treat a missing report as validated, and never branch on the text of a line, only on the exit codes. Carry both exit codes to Step 3 too.
<!-- contract-report:upgrade-step2c:end -->

#### 2c.1 Skills reconciliation (.claude/skills/)

List directories under `$EDIKT_TEMPLATES/skills/`. For each, check whether `.claude/skills/{name}/SKILL.md` exists in the project.

Unlike agents, these are edikt's own on-demand methodology packages (deciding what qualifies as an ADR vs. invariant vs. guideline, and similar always-true-for-edikt content) — not project-specific and not meant to be hand-edited. There is no core/optional split and no diff/merge step: any skill the current version's templates declare that the project lacks is installed unconditionally, byte-identical, the same way it is on fresh init (§4, "Skills").

```
  ✓ Skills          1 new package → .claude/skills/edikt-governance-authoring/
```

If a project has hand-edited a skill file, leave it alone — do not overwrite a file whose content already differs from `$EDIKT_TEMPLATES/skills/{name}/SKILL.md`; only install what's missing.

**How to install a missing skill.** The write guard treats `.claude/skills/edikt-*/SKILL.md` as generated output and refuses a tool write to it; the in-progress marker is the signal this command already uses for its own writes. For each missing skill, in this order, one tool call per step:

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

#### 2e-bis. Project templates check — delegated to doctor

The three per-artifact project templates (`.edikt/templates/adr.md`, `invariant.md`, `guideline.md`) are user-owned, team-shared and committed to git. `/edikt:upgrade` never writes, verifies or classifies them: `edikt doctor` reports each one as present or missing with the remedy (`/edikt:init --reset-templates`), and it is the one place that diagnosis lives. Upgrade only carries the contract: **Never overwrite project templates** — an existing template MUST NOT be touched. **Never auto-run init.** Even when doctor reports a template missing, `/edikt:upgrade` does NOT invoke `/edikt:init` on the user's behalf.

#### 2e. Rule packs check

**The subject set is the project's `rules:` mapping in `.edikt/config.yaml` (its keys), never the contents of `.claude/rules/`.** That directory is shared with compiled governance (`governance.md` and `governance/`), which is not a rule pack, and walking what is installed can only find what is already there: a pack the config declares and the project lacks would read as nothing to do.

- `rules:` absent, null or `{}` → the project opted out of rule packs. Skip, and report `no rule packs declared` in the Step 3 summary.
- Otherwise, take each key as a pack name. A name that does not match `^[a-z][a-z0-9-]*$` is reported as invalid and skipped; it is never put in a path.
- A pack with `.claude/rules/<name>.md` present is **installed**: compare it as below.
- **Overridden:** a pack with `.edikt/rules/<name>.md` (else the legacy `.edikt/templates/<name>.md`) is the project's own. It is installed from the override and is never "outdated" against the template, whatever the template's `version:`. Report it as `<name>: overridden (<override path>)` and do not replace it from the template. Only the drift comparison below applies to it, and its Overwrite reinstalls from the override.
- A pack with no `.claude/rules/<name>.md` is **declared, not installed**. If `templates/rules/_registry.yaml` under `$EDIKT_TEMPLATES` has no entry for the name and the project has no override file for it, report it as `declared, unknown to this version` and install nothing. Otherwise list it for the Step 3 summary and install it in Step 5 once the user confirms.

Installed packs, same logic as `/edikt:rules-update`:
- Compare `version:` frontmatter in installed vs template, except for an overridden pack (above)
- Only flag as outdated if installed version < template version
- Skip files without `<!-- edikt:generated -->` marker (manually edited)
- Skip files not in the registry (custom rules)
- **Hash comparison, normalised (SR-005):** For files with `edikt:generated` marker, compare against the template using normalised content, not raw bytes. Comparing raw bytes flags a line-ending conversion or trailing-whitespace stripping — the shapes a checkout under `core.autocrlf` or an editor's save-on-format applies to any tracked file — as a user edit, on a file the user never touched. (This is NOT the same class of problem §2c's stack-filter step solves, and it does not transfer here: no rule-pack template under `templates/rules/` carries an `<!-- edikt:stack:... -->` block, so §2c applies no filter §2e would need to match, and `edikt`'s own `PostToolUse` hook has no `.md` case — it never touches a rule pack. The reachable producers of a byte-level, non-content difference on this path are a line-ending/whitespace-normalising checkout or editor, nothing edikt itself runs.) The expected side is what init would install, not the raw template: the project override (`.edikt/rules/`, then the legacy `.edikt/templates/`) or the template, with no extension file (extension files are not supported yet), so a pack installed from an override is not reported as edited. Normalise both sides before hashing, never after — a real edit still changes the normalised content and is still caught. The block **emits its decision** rather than only assigning it — a value assigned to a shell variable dies with its subshell, and only a printed line is something a caller (or a test) can observe:

```bash
# edikt-test-block: rule-pack-drift-normalisation
# Input: the first argument is a file path. Output: stdout = its drift-comparison form.
normalize_for_drift() {
  sed -e 's/\r$//' -e 's/[[:space:]]*$//' "${1}"
}
# What init would install: the project override (.edikt/rules/, else the legacy
# .edikt/templates/), else the built-in pack. No extension file is read.
EXPECTED="$EDIKT_TEMPLATES/rules/${tier}/${name}.md"
[ -f ".edikt/templates/${name}.md" ] && EXPECTED=".edikt/templates/${name}.md"
[ -f ".edikt/rules/${name}.md" ] && EXPECTED=".edikt/rules/${name}.md"
RULE_DRIFT=""
INSTALLED_NORM=$(normalize_for_drift ".claude/rules/${name}.md") || RULE_DRIFT=unmeasured
TEMPLATE_NORM=$(normalize_for_drift "$EXPECTED") || RULE_DRIFT=unmeasured
if [ "${RULE_DRIFT:-}" = unmeasured ]; then
  printf 'RULE_DRIFT=unmeasured\n' >&2
  return 1 2>/dev/null || exit 1
elif [ "$INSTALLED_NORM" != "$TEMPLATE_NORM" ]; then
  RULE_DRIFT=modified
else
  RULE_DRIFT=clean
fi
printf 'RULE_DRIFT=%s\n' "$RULE_DRIFT"
```

  If the block fails, keep the installed file and report the check as unmeasured with `UPGRADE_FAILED=1`.

  `RULE_DRIFT=modified` is what flags a pack as edited below — never a raw hash. If hashes (now: normalised forms) differ, flag as modified:
  ```
  ⚠ .claude/rules/go.md has edikt:generated marker but content differs from template.

    [1] Overwrite — reinstall what init would install: your override if you have one, else the latest template
    [2] Keep mine — remove the marker, edikt won't touch this file again
    [3] Show diff — see what changed before deciding
  ```
  If user picks [2], remove the `<!-- edikt:generated -->` marker and report:
  ```
  ✅ .claude/rules/go.md is now yours. edikt will never overwrite it again.
  ```

### 3. Show Upgrade Summary

Show what will change in this project before touching anything:

```
EDIKT UPGRADE
─────────────────────────────────────────────────────
Hooks (.claude/settings.json)
  ⬆  SessionStart   — inline bash → script reference
  ⬆  PostToolUse    — missing, will add auto-format hook
  ⬆  PreToolUse     — missing entry pre-tool-use.sh (type already present, script was never added)

Agents (.claude/agents/)
  ⬆  dba.md   — template added 12 lines (pure expansion, safe to apply)
  ⚠  security.md  — installed file has 8 lines not in template (USER DIVERGENCE — preview diff before accepting)
  ⬆  evaluator.md  — declared always-installed, missing (will install)
  ✓  architect.md  — up to date
  ✓  sidecar-extractor.md  — up to date
     Extraction contract (installed now): <the line from the first Step 2c call, verbatim>
     Extraction contract (template): <the line from the second Step 2c call, verbatim>

Rule packs (.claude/rules/)
  ⬆  go.md          1.0 → 1.2
  ⬆  code-quality.md 1.0 → 1.1
  ✓  testing.md      — up to date
  —  my-custom.md    — custom, skipped
  —  security.md     — manually edited, skipped

Config (.edikt/config.yaml)
  ⬆  artifacts: block missing — enables database-type-aware spec-artifacts

CLAUDE.md
  ⬆  old HTML sentinels → visible markers (Claude Code v2.1.72+ hides HTML comments)

─────────────────────────────────────────────────────
4 hook changes, 2 agents, 2 rule packs, 1 config addition, 1 CLAUDE.md migration
```

<!-- contract-report:upgrade-step3:start -->
**The extraction contract prints on every run that reaches this summary**, directly under the `sidecar-extractor` row of the Agents section, as exactly these two labelled lines, always both, indented to match, each followed by that Step 2c call's report verbatim:

```
Extraction contract (installed now): <the line from the first Step 2c call, verbatim>
Extraction contract (template): <the line from the second Step 2c call, verbatim>
```

They print when the row reads up to date, when the project's extractor is marked custom, and when the summary would otherwise say "Already up to date". Do not compare the two lines' text. Add one sentence of instruction saying which one the project ends up with: the template's when this run installs or replaces `sidecar-extractor`, and the installed one when that row is custom, preserved or skipped.

When EITHER Step 2c call's exit was not 0, print this one fixed line beneath them:

```
Compiling a sidecar for a new or edited artifact still works; review the result. Whether re-extraction is available: edikt gov reextract --status
```

When both exits were 0: nothing beneath them.

This is information ahead of the confirmation in Step 4, not a question: it adds no prompt and changes no default. When a line says the state is UNMEASURED, it ends with what to do about it: show it in full, and do not attempt that repair yourself, because changing an agent file is the user's decision.
<!-- contract-report:upgrade-step3:end -->

Declared packs that are not installed are listed in this summary, one line each, before the confirmation. Say that the pack was declared and missing, and that removing its entry from `rules:` in `.edikt/config.yaml` is how to keep it out, because a pack deleted on purpose comes back otherwise:
```
Rule packs (.claude/rules/)
  ⬆  go.md           — declared in rules:, not installed (will be installed; remove "go" from rules: to keep it out)
  ?  my-pack.md      — declared, unknown to this version (nothing installed)
```

When `rules:` is absent or empty, show:
```
Rule packs (.claude/rules/)
  —  no rule packs declared
```
When `rules:` names packs and none is installed, show the `⬆` lines above and no "up to date" lines; the count in the closing line is "N declared, not installed (will be installed)". Never show "no rule packs installed": it conflates a project that opted out with one that has packs to install.

#### Maintenance preview — use the apply blocks themselves

Before Step 4, assemble ONE Bash tool call from this command text:

1. Copy the `maintenance-preview-preamble` shell block below, verbatim.
2. Append every shell block whose first line is
   `# edikt-test-block: <name>-maintenance`, verbatim, in document order.
   These blocks appear in Steps 5 and 6; include each exactly once, without
   running their surrounding apply instructions or the version-pin writer.
3. Append the `maintenance-preview-close` shell block below, verbatim.

Execute that assembled script once, in the project working directory, with
all saved Step 1–3 shell inputs restored (including `EDIKT_BIN`,
`EDIKT_TEMPLATES`, `INSTALLED_VERSION`, `PROJECT_VERSION` and the accumulated
`UPGRADE_*` results). Do not use separate shells or subshells for its blocks:
they share counters and pending-work state. Repeating a block fails, so a
duplicate cannot compensate for an omitted block. Use the body the host supplied;
no command-file lookup or repository knowledge is needed.

Each maintenance block supports detect and apply modes and increments the
shared counter only after completing its detect evaluation. A repository test
checks the literal expected count against all tagged maintenance blocks,
rejects duplicate tags, missing increments or detect branches and unsupported
fences, replacing the self-scanner's no-second-list guarantee.
A missing, empty, incomplete or failed preview is an error, never a no-op.
Detection writes no project files. Its read-only stale-plan call runs only
when the recorded and installed versions match; a version change already
requires confirmation and defers that gated pass until after the pin write.

```bash
# edikt-test-block: maintenance-preview-preamble
MAINTENANCE_MODE=detect
MAINTENANCE_PENDING=0
MAINTENANCE_EVALUATED=0
MAINTENANCE_PREVIEWED=no
MAINTENANCE_COMPLETED=:
maintenance_record_evaluation() {
  case "$MAINTENANCE_COMPLETED" in
    *":${1}:"*) echo 'maintenance preview UNMEASURED: duplicate evaluation' >&2; exit 1 ;;
  esac
  MAINTENANCE_COMPLETED="${MAINTENANCE_COMPLETED}${1}:"
}
```

The closing block goes after all tagged maintenance blocks in that same call:

```bash
# edikt-test-block: maintenance-preview-close
MAINTENANCE_EXPECTED=3
[ "${MAINTENANCE_EVALUATED:-0}" -gt 0 ] &&
  [ "${MAINTENANCE_EVALUATED:-0}" -eq "$MAINTENANCE_EXPECTED" ] || { echo 'maintenance preview UNMEASURED: incomplete evaluation' >&2; exit 1; }
MAINTENANCE_MODE=apply
MAINTENANCE_PREVIEWED=yes
printf 'Maintenance preview: %s/%s passes evaluated; may have work=%s\n' "$MAINTENANCE_EVALUATED" "$MAINTENANCE_EXPECTED" "$MAINTENANCE_PENDING"
```

Carry these results across tool calls. Set `STEP2_PENDING=0` only after all
Step 2 checks found nothing to apply; otherwise set it to `1`. Include any
deferred migration case that needs a write in pending work. Missing results
are unmeasured, never zero. Include each preview's proposed change in the plan.
Run report-only passes (compile schema note and remaining post-upgrade reports)
on either path; they do not need confirmation. Their notes still set
`UPGRADE_NOTES=1` and prevent an unqualified already-current result.

### 4. Confirm

First run this decision using the preview results, not another detection list:

```bash
# edikt-test-block: upgrade-confirmation-decision
[ "${MAINTENANCE_PREVIEWED:-no}" = yes ] || { echo 'maintenance preview UNMEASURED — cannot decide confirmation' >&2; exit 1; }
case "${STEP2_PENDING:-unknown}:${MAINTENANCE_PENDING:-unknown}" in
  0:0|0:1|1:0|1:1) : ;;
  *) echo 'upgrade work UNMEASURED — cannot decide confirmation' >&2; exit 1 ;;
esac
UPGRADE_NEEDS_CONFIRMATION=yes
if [ "$INSTALLED_VERSION" = "$PROJECT_VERSION" ] &&
   [ "$STEP2_PENDING" = 0 ] && [ "$MAINTENANCE_PENDING" = 0 ] &&
   [ "$UPGRADE_FAILED" = 0 ]; then
  UPGRADE_NEEDS_CONFIRMATION=no
fi
```

On `UPGRADE_NEEDS_CONFIRMATION=no`, ask no question. Skip the Step 5 apply
blocks, the version-pin writer and all deferred writes; finish the read-only
reports and final result in Step 6. Set `POST_PIN_READY=1` for the wording
report only: the pin read in Step 1 already matches, so that report is reachable
without a pin write. The matching pin stays byte-identical.
On `yes`, continue below. Silence is cancellation only on this work path.

**If any agent has USER DIVERGENCE**, prompt for each diverged agent
individually BEFORE the main confirmation. With no human to answer, take the
safe side — `[3] Skip`: the diverged agent is excluded from the upgrade list,
no customization is replaced, and the question is recorded as answered by
default rather than given.

<!-- stop: agent-user-divergence -->
```
⚠  security.md has content not in the template.
   Showing diff (installed vs template):

   [diff output — deletions shown as - lines, additions as +]

   Your options:
     [1] Apply template — REPLACES your customizations (you'll lose the - lines)
     [2] Keep mine     — add `<!-- edikt:custom -->` marker so upgrade skips this forever
     [3] Skip          — don't change this file now, ask again next upgrade

   Choice [1/2/3]:
```

If user picks [2], add the `<!-- edikt:custom -->` marker at the top of the file (after frontmatter if any) and report:
```
✓ security.md is now yours. Upgrade will skip it from now on.
```

If user picks [3], exclude it from the agent upgrade list.

Then ask the main confirmation:

<!-- stop: apply-upgrades -->
```
Apply these upgrades? (y/n/select)
  y      — apply all
  n      — cancel
  select — choose which sections to apply (hooks / agents / rules / config / claude.md)
```

**Agents classified as PURE EXPANSION** can be auto-applied with `y` without individual confirmation — they're provably safe (no deletions).

Wait for response when work is pending, including on an already-pinned project. Confirmation covers
the maintenance passes as well as the selected sections. If `select`, ask
separately for each section; do not raise the pin if the user cancels, or while
any selected apply work has failed. Capture an affirmative response as
`UPGRADE_CONFIRMED=yes`; a default, silence or cancellation is not affirmative.

Pass the captured answer as `UPGRADE_ANSWER` to this block; leave it unset
when nobody answered. Run it on either path — the no-work path emits no prompt
and does not grant confirmation. On `select`, collect section choices before
setting `UPGRADE_CONFIRMED=yes` and applying the selected work.

```bash
# edikt-test-block: upgrade-confirmation-answer
UPGRADE_CONFIRMED=no
case "${UPGRADE_NEEDS_CONFIRMATION:-unknown}" in
  no) : ;;
  yes)
    printf '%s\n' 'Apply these upgrades? (y/n/select)'
    case "${UPGRADE_ANSWER:-n}" in
      y) UPGRADE_CONFIRMED=yes ;;
      select) : ;; # The host collects section choices before applying anything.
      *) echo 'Upgrade cancelled — approval still outstanding; no upgrades applied.'; exit 1 ;;
    esac ;;
  *) echo 'confirmation decision UNMEASURED' >&2; exit 1 ;;
esac
```

With no human to answer, take the safe side — `n`: print the upgrade plan,
apply nothing, record the answer as taken by default rather than given, and
exit non-zero so a pipeline cannot read "nothing applied" as "already current".
The approval stays outstanding; the plan above is what a human resumes from.

If cancelled:
```
Upgrade cancelled — no changes made.
```

On cancellation, do not write the pin or run the deferred calls. List them as
**still owed**, with these commands, explicitly labelled to run only after a
confirmed `/edikt:upgrade` records the version:

- Wording report, when Step 1.5b ran: `EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" gov check-rules`.
- Duplicate-id repair, when reported: `EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" gov compile --skip-verify`.
- Each pending per-artifact case: its exact `/edikt:adr:compile <record-path>`,
  `/edikt:invariant:compile <record-path>`, `/edikt:guideline:compile <record-path>`,
  or `/edikt:gov:reextract <id>` command, with the actual record/id.
- Stale-plan cleanup: `EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" phasea prune-stale`.

The remedy while the pin is still old is to re-run `/edikt:upgrade` and confirm;
these deferred commands are not instructions to bypass the gate now.

### 5. Apply Upgrades

#### Hooks

If §2a set `PROJECT_SETTINGS_REPAIR_FAILED=1`, skip this entire subsection's project settings writes. The repair remains owed; do not use the merge below to retry it.

**Use the `Bash` tool for the settings merge.** The managed-region guard
protects `.claude/settings.json` against `Edit` and `Write`. Read the current
file and template from the project root. Use a JSON processor already
available to the host, such as `jq`, with the portable `HOOK_DIR` from §2a
passed as data. The pseudocode below specifies the transformation. It
requires no Python interpreter on the user's machine. If no JSON processor
is available, leave settings untouched and report the merge as outstanding.
Preserve unrelated settings and custom hooks, including those with a
template basename under a different directory. Keep each group's `matcher`
and `if` selectors.

Merge at the individual command-BASENAME level, never by replacing a whole hook type's array — a whole-array replace silently discards user-added entries under that type, and a type-level "already present, skip" check silently leaves out any template basename the installed array doesn't yet have (§2a above). Two passes: add what §2a found missing, then remove what a release retired (never a user's own addition):

```python
# Pseudocode
import os.path

settings = read_json('.claude/settings.json')
template_text = read_file('$EDIKT_TEMPLATES/settings.json.tmpl')

# CRITICAL: substitute ${EDIKT_HOOK_DIR} BEFORE parsing as JSON.
# The host runs `command:` strings through a shell, but nothing sets
# EDIKT_HOOK_DIR in a hook's environment — an unsubstituted placeholder
# expands to "" and fails with /bin/sh: /<hook>.sh: No such file or directory.
# hook_dir is HOOK_DIR from §2a, passed in the environment: the PORTABLE form
# this committed file carries ("$CLAUDE_PROJECT_DIR"/.edikt/hooks for a
# project-mode install, $HOME/.edikt/hooks otherwise). It contains '"' in the
# project case, so it is JSON-escaped for the raw-text substitution.
PROJECT_ROOT = os.getcwd()   # the merge runs from the project root
hook_dir = os.environ.get("HOOK_DIR") or "$HOME/.edikt/hooks"
template_text = template_text.replace("${EDIKT_HOOK_DIR}", json.dumps(hook_dir)[1:-1])
template_hooks = json.loads(template_text)['hooks']

def basename(command):
    return os.path.basename(command)

# One hook dir has three spellings in the wild, and every comparison below
# treats them as the same directory: the token form ($HOME/... or
# $CLAUDE_PROJECT_DIR/...), the quoted token form ("$HOME"/... or
# "$CLAUDE_PROJECT_DIR"/...), and the expanded absolute path an older install
# wrote. Comparing the raw strings would read an edikt hook written in one
# spelling as a user's own hook in another — and never retire it.
def expand(command):
    for token, value in (('"$CLAUDE_PROJECT_DIR"', PROJECT_ROOT), ('$CLAUDE_PROJECT_DIR', PROJECT_ROOT),
                         ('"$HOME"', HOME), ('$HOME', HOME)):
        if command.startswith(token + '/'):
            return value + command[len(token):]
    return command

# ── Pass 1: add every template basename missing from the installed set,
# for EVERY hook type the template declares — not a hardcoded subset, so a
# future template addition never goes stale here the way an enumerated list
# would. Grouped by (matcher, if) selector, so an unconditional group's
# commands never land inside a filtered one or vice versa.
for hook_type, template_groups in template_hooks.items():
    installed_groups = settings.setdefault('hooks', {}).setdefault(hook_type, [])
    installed_basenames = {
        basename(h['command'])
        for group in installed_groups
        for h in group.get('hooks', [])
    }
    for template_group in template_groups:
        selector = (template_group.get('matcher'), template_group.get('if'))
        missing = [h for h in template_group.get('hooks', [])
                   if basename(h['command']) not in installed_basenames]
        if not missing:
            continue
        target = next((g for g in installed_groups
                        if (g.get('matcher'), g.get('if')) == selector), None)
        if target is None:
            target = {k: v for k, v in template_group.items() if k != 'hooks'}
            target['hooks'] = []
            installed_groups.append(target)
        target['hooks'].extend(missing)
        for h in missing:
            report(f"{hook_type}: added {basename(h['command'])} (new in this template)")

# ── Pass 2: remove a RETIRED edikt hook — one this release's template no
# longer ships anywhere under its type AND whose script file no longer
# exists on disk. In 0.9.0 that is verify-gate.sh and inject-directives-pre.sh:
# edikt no longer injects rule text into a write in progress, so neither
# hook has a job left to do; a 0.8.x settings.json
# registers both, and this pass prints `removed verify-gate.sh` and
# `removed inject-directives-pre.sh` for them. Ownership is decided by directory, not by "was it in the
# template last time": a command whose directory resolves — after expand(),
# in any of its three spellings — to edikt's hook dir is edikt's own; anything
# else (a real user-added hook, wherever it points) is NEVER touched by this
# pass, template membership or not.
template_basenames_by_type = {
    hook_type: {basename(h['command']) for g in groups for h in g.get('hooks', [])}
    for hook_type, groups in template_hooks.items()
}
for hook_type, groups in list(settings.get('hooks', {}).items()):
    for group in groups:
        kept = []
        for h in group.get('hooks', []):
            cmd = h['command']
            owned_by_edikt = os.path.dirname(expand(cmd)) == expand(hook_dir)
            still_shipped = basename(cmd) in template_basenames_by_type.get(hook_type, set())
            file_exists = os.path.exists(expand(cmd))
            if owned_by_edikt and not still_shipped and not file_exists:
                report(f"{hook_type}: removed {basename(cmd)} (retired from the template, file no longer exists)")
                continue
            kept.append(h)
        group['hooks'] = kept
    settings['hooks'][hook_type] = [g for g in groups if g.get('hooks')]

# Sanity check before writing — block any leftover placeholders.
serialized = json.dumps(settings)
assert "${EDIKT_HOOK_DIR}" not in serialized, "settings.json still contains unsubstituted placeholders"
write_json('.claude/settings.json', settings)
```

**Pass 3 — the other scope, on consent only.** Hooks belong at exactly one scope, and this pass writes the project's
`.claude/settings.json`.
A hook ALSO registered in the user-scope settings fires twice per event: 13
hooks did so for weeks on the reference machine, each event doing its work
twice while a warning nobody acted on scrolled past.

Read the user-scope settings file `USER_SETTINGS`, resolved in §2a (block
`user-settings-path`) through the active profile — `CLAUDE_HOME`, then
`CLAUDE_CONFIG_DIR`, then `$HOME/.claude` — and through any symlink. Skipping
the middle rung inspects a file the running profile does not read, reports no
duplicates, and leaves the doubled hooks firing.

For every hook basename registered in BOTH that file and the project's, print
the pair and ASK before touching anything:

<!-- stop: remove-user-scope-duplicates -->
```
N hook(s) are registered at both user and project scope and fire twice per event:
  SessionStart/session-start.sh
Remove the user-scope duplicates from {USER_SETTINGS} (a .bak is written beside it)? [y/N]:
```

On `y`, remove only those entries from the resolved file and report each one.
On anything else — including no human to answer, which takes the safe side and
is recorded as answered by default rather than given — print `left as-is — the
duplicate-invocation guard covers the interim` and continue; never edit the user's file silently, and never
remove an entry whose command does not resolve under `hook_dir` (it is theirs,
not edikt's). "Resolves" means after `expand()` above: the user file commonly
carries the expanded absolute path or `$HOME/.edikt/hooks` while the project
carries `"$CLAUDE_PROJECT_DIR"/.edikt/hooks` — the same hook in different
spellings is still a duplicate, matched by basename and owned by directory. `edikt doctor` reports the same doubling as a 🔴 with the
measured cost from the hook journal, so a declined removal is still visible.

**Never remove** a hook command whose directory does not resolve under `hook_dir` (the user may have added their own, wherever it points) — Pass 2 above is the one narrow, ownership-checked exception: an edikt-owned command (`hook_dir`-resolved) whose basename this release no longer ships anywhere, and whose file no longer exists, is retired, not user-added, and gets removed with the removal reported. This upgrade never overwrites user-added hooks — everything else it only updates or adds.

#### Agents

Save the confirmed `agents.custom` and `agents.declined` edits from Step 2c without changing other config keys. Only report completed edits.

For each outdated agent:
1. Read the installed file
2. Read the template
3. Replace the installed file with the template content
4. Print, once per run in which any agent was replaced: `agents replaced — the host caches agent definitions at session start; restart the session before the next extraction, or the old definition runs and the fix appears not to have landed.` (This is the documented field failure: an extractor re-run in the same session reproduced an over-claim the new template forbids, D58.)

For each missing always-installed agent listed in Step 3, install it now that the upgrade is confirmed, and report each one by name. A copy that failed is reported as NOT installed, never as installed:

```bash
# edikt-test-block: always-installed-agents
ALWAYS="$(awk '/^always:/{f=1;next} /^[a-z_]+:/{f=0} f && /^  - /{print $(2)}' "$EDIKT_TEMPLATES/agents/_registry.yaml")" || { echo 'always-installed agents UNMEASURED: could not read registry' >&2; exit 1; }
[ -n "$ALWAYS" ] || { echo 'always-installed agents UNMEASURED: registry declares no agents' >&2; exit 1; }
AGENT_FAILS=0
AGENT_COUNT=0
AGENT_EXPECTED="$(printf '%s\n' "$ALWAYS" | awk 'END {print NR}')"
# Both shells split unquoted command substitution; no here-document temp file.
for slug in $(printf '%s\n' "$ALWAYS"); do
  AGENT_COUNT=$((AGENT_COUNT+1))
  printf '%s\n' "$slug" | grep -qE '^[A-Za-z0-9._-]+$' || { echo 'invalid registry agent slug' >&2; exit 1; }
  src="$EDIKT_TEMPLATES/agents/$slug.md"
  dst=".claude/agents/$slug.md"
  [ -f "$src" ] || { printf '%s\n' "  ⚠ Agent            $slug declared in the registry but absent from the payload — reinstall edikt"; AGENT_FAILS=$((AGENT_FAILS+1)); continue; }
  if [ ! -f "$dst" ]; then
    if mkdir -p .claude/agents && cp "$src" "$dst" && cmp -s "$src" "$dst"; then
      printf '%s\n' "  ✓ Agent            installed $slug (declared always-installed; it was missing)"
    else
      printf '  ✗ Agent            %s NOT installed: copy or verification failed; the dispatch will not reach a specialist until it is installed\n' "$slug"
      printf '  Run: mkdir -p .claude/agents && cp %q %q\n' "$src" "$dst"
      AGENT_FAILS=$((AGENT_FAILS+1))
    fi
  fi
done
if [ "$AGENT_COUNT" -ne "$AGENT_EXPECTED" ]; then
  printf 'always-installed agents UNMEASURED: processed %s of %s registry entries\n' "$AGENT_COUNT" "$AGENT_EXPECTED" >&2
  AGENT_FAILS=$((AGENT_FAILS+1))
fi
[ "$AGENT_FAILS" -eq 0 ]
```

A non-zero result here is reported in the final summary as agents NOT installed, never as installed, and the upgrade continues. Show the copy's own error text and the printed command for each missing agent; the user can run that exact command from the project root.

**If the shell cannot write into `.claude/agents/`, use the same route as the skill package step (§2c.1).** For each missing agent, in this order, one tool call per step:

1. Create the marker, in one Bash call: `mkdir -p .edikt/state && touch .edikt/state/.migration-in-progress`.
2. Write `.claude/agents/{slug}.md` with the Write tool, content byte-identical to `$EDIKT_TEMPLATES/agents/{slug}.md`.
3. Verify and remove the marker, in one Bash call that removes it whether or not the comparison passes: `cmp -s "$EDIKT_TEMPLATES/agents/{slug}.md" ".claude/agents/{slug}.md"; rc=$?; rm -f .edikt/state/.migration-in-progress; exit "$rc"`.
4. Report the agent installed only when that comparison passed; otherwise report it NOT installed and say why. Never leave the marker behind, including when step 2 is refused or interrupted: if the Write fails, still run step 3 before anything else. A marker left on disk switches the write guard off for the whole project.

Keep the failed shell attempt in the report. Clear that agent's outstanding failure only after the comparison passed; an agent still NOT installed keeps `UPGRADE_FAILED=1`, so the upgrade is never reported complete while its install is owed. If the Write is refused too, carry the printed user command into the summary.

The registry loop already covers `evaluator.md`. Do not copy or report it twice.

**`evaluator-headless.md` is NOT copied here, and must not be.** It has no frontmatter, is never Task-dispatched, and every caller resolves it from the install root — `${EDIKT_ROOT:-${EDIKT_HOME:-$HOME/.edikt}}/current/templates/agents/evaluator-headless.md`, or the project-mode `.edikt/current/templates/agents/...` (see `commands/sdlc/plan.md`'s headless branch). Nothing reads `.claude/agents/evaluator-headless.md`.

Copying it there wrote a file no code path opens and reported it as installed — work with no effect, announced as work done. Its absence from `templates/agents/_registry.yaml`'s `always:` list is correct, not a gap, and so is its absence from `.claude/agents/`.

For each new **optional** agent the user accepted:
1. Copy the template to `.claude/agents/{slug}.md`
2. Report: `✓ Installed gtm.md — go-to-market strategy review`

For each new optional agent the user declined:
1. Do NOT install
2. Add slug to `agents.declined` in `.edikt/config.yaml` so future upgrades don't ask again
3. Report: `— Skipped gtm.md (added to agents.declined)`

Skip agents without a matching template. Skip user-created agents (no matching template slug).

#### CLAUDE.md

Already fully handled in §2b (ADR-067) — sentinel syntax migration, content-currency  edikt-guard:allow
detection, and the resulting write (fast-preserve / resynth-safe-replace / bootstrap
reconciliation / three-way prompt) all run inline during detection, the same way §2c's
agent provenance flow does. Nothing further happens here.

#### Rule packs

Same as `/edikt:rules-update` logic — replace outdated packs, skip manually edited, custom and overridden ones. A pack with an override (`.edikt/rules/<name>.md`, else the legacy `.edikt/templates/<name>.md`) is never replaced from the template here.

When `rules.<name>.extend` is set (block or flow style) for a pack this step installs or replaces, print one line, never skip it silently: `⚠ <name>: rules.<name>.extend (<file>) is not applied in this version — copy the pack into .edikt/rules/<name>.md and add the rules there`

For each pack listed as declared, not installed in Step 3, install it exactly as `/edikt:init` installs a rule pack: follow the rule-install procedure under `.claude/rules/` in `commands/init.md` (the project override first, otherwise the template at the tier path `templates/rules/_registry.yaml` gives for the name, written to `.claude/rules/<name>.md`, including its not-applied notice for a configured extension file). Do not restate or vary those steps here. Report each one by name as installed because it was declared and missing, and report a failed write as NOT installed with the reason.

#### Compiled governance — remove what this version retired

`gov compile` writes the compiled tree and never deletes from it: a file a
release stops producing simply stays, and the model keeps loading it. The
write-time channel's `directive-index.yaml` is the live case: edikt no
longer injects rule text into a write in progress, so the file is dead
weight, still on disk in every project that compiled before the upgrade,
and removed by nothing. A rule the corpus no longer states, enforced anyway,
is the same class as a stale hook registration.

Two mechanisms, because a payload cannot enumerate what it no longer
produces:

1. **A retired-name list**, reviewed per release. This is the only way a file
   the current compiler never emits can be named at all, so it is explicit
   data in this procedure rather than something derived.
2. **A leftover REPORT** against the compile's own manifest. Every rendered
   surface is listed with its SHA in `.claude/rules/governance/manifest.yaml`;
   a file in that directory the manifest does not list was produced by
   something else. It is reported, never removed — ownership is not provable
   for a file nobody's manifest claims, and the hooks pass's rule holds here
   too.

```bash
# edikt-test-block: retired-governance-maintenance
case "${MAINTENANCE_MODE:-apply}" in
  detect) : ;;
  apply) [ "${UPGRADE_CONFIRMED:-no}" = yes ] || { echo 'governance maintenance not confirmed' >&2; exit 1; } ;;
  *) echo 'invalid maintenance mode' >&2; exit 1 ;;
esac
if [ -e .claude/rules/governance ]; then
  [ -d .claude/rules/governance ] && [ -r .claude/rules/governance ] &&
    [ -x .claude/rules/governance ] || { echo 'governance maintenance UNMEASURED: directory unavailable' >&2; exit 1; }
  # 1. Retired by name, with the release that retired each.
  for retired in directive-index.yaml; do
    if [ -e ".claude/rules/governance/$retired" ]; then
      if [ "${MAINTENANCE_MODE:-apply}" = detect ]; then
        MAINTENANCE_PENDING=1
        printf '%s\n' "  · Governance       will remove $retired (retired with the write-time channel)"
      else
        rm -f ".claude/rules/governance/$retired" || exit 1
        UPGRADE_CHANGED=1
        printf '%s\n' "  ✓ Governance       removed $retired (retired with the write-time channel)"
      fi
    fi
  done

  if [ "${GOVERNANCE_NOTES_REPORTED:-no}" != yes ]; then
  # 2. Anything else the manifest does not claim: REPORTED, not removed.
  # A missing manifest means the project has not compiled since the surface
  # existed — say that, rather than treating every file as unclaimed.
  if [ -f .claude/rules/governance/manifest.yaml ]; then
    for f in .claude/rules/governance/*; do
      [ -e "$f" ] || continue
      base="$(basename "$f")"
      [ "$base" = "manifest.yaml" ] && continue
      # Already handled above; it will be absent in apply mode.
      [ "$base" = "directive-index.yaml" ] && continue
      if ! grep -qF -- "$base" .claude/rules/governance/manifest.yaml; then
        UPGRADE_NOTES=1
        printf '%s\n' "  ⚠ Governance       $base is not listed in manifest.yaml — not produced by this compiler; review and delete by hand"
      fi
    done
  else
    UPGRADE_NOTES=1
    echo "  · Governance       manifest.yaml absent — leftover surfaces UNMEASURED (run /edikt:gov:compile)"
  fi
  GOVERNANCE_NOTES_REPORTED=yes
  fi
fi
if [ "${MAINTENANCE_MODE:-apply}" = detect ]; then
  maintenance_record_evaluation retired-governance-maintenance || exit $?
  MAINTENANCE_EVALUATED=$((MAINTENANCE_EVALUATED+1))
fi
```

Report each removal on its own line, the way the hooks pass does. Remove
nothing whose ownership is not provable: a file under `.claude/rules/` that
edikt's compiler never produced is the user's, and this pass leaves it.

#### Compile schema check

Check if the project's generated governance is stale vs the current compile schema.

1. Read the constant `COMPILE_SCHEMA_VERSION` from `$EDIKT_TEMPLATES/commands/gov/compile.md` (or `commands/gov/compile.md` in the installed templates).
2. Read `.claude/rules/governance.md` (if it exists) and extract `compile_schema_version` from its YAML frontmatter.
3. Compare:
   - **Lower than current**: note `governance.md compiled with schema v{old} (current: v{new}) — run /edikt:gov:compile to regenerate`
   - **Equal**: no note
   - **Higher than current**: note `governance.md compiled with schema v{n}, but this edikt only supports v{current}. Upgrade edikt globally first.`

This check does not dispatch `/edikt:gov:compile`. The confirmed upgrade's final deterministic `gov compile --skip-verify` below refreshes the compiled surfaces, including `AGENTS.md` when configured; carry any failure into the summary.

**Important**: Never enforce `compiled_by` or `compiled_at` equality with the current edikt version. Those fields are informational HTML comments only — they tell humans when/who produced the file, but do not drive any decision.

#### Project templates (v0.6.0+)

**Never overwrite project templates under `.edikt/templates/`.** Existing `.edikt/templates/adr.md`, `.edikt/templates/invariant.md` and `.edikt/templates/guideline.md` MUST NOT be touched by `/edikt:upgrade` — they are user-owned. A missing one is `edikt doctor`'s finding (Broken state when all three are missing, Partially configured when some are), not this command's; nothing here prints it twice. **Bump `edikt_version` in config** after the upgrade completes successfully.

#### Schemas — install-if-absent, refresh-on-drift

The JSON schemas commands and the extractor resolve project-locally (`.edikt/schemas/*.schema.json`) are copies of the version's payload, not user content. Reconcile them against the payload's set — every `templates/schemas/*.schema.json` the installed version ships, which is the manifest for this surface — never against what the project happens to have:

```bash
# edikt-test-block: payload-schema-maintenance
case "${MAINTENANCE_MODE:-apply}" in
  detect) : ;;
  apply) [ "${UPGRADE_CONFIRMED:-no}" = yes ] || { echo 'schema maintenance not confirmed' >&2; exit 1; } ;;
  *) echo 'invalid maintenance mode' >&2; exit 1 ;;
esac
[ -d "$EDIKT_TEMPLATES/schemas" ] && [ -r "$EDIKT_TEMPLATES/schemas" ] &&
  [ -x "$EDIKT_TEMPLATES/schemas" ] || { echo 'payload schemas UNMEASURED: manifest directory unavailable' >&2; exit 1; }
schema_count=0
# Only allowlisted basenames cross the newline-delimited listing. Keep the
# payload directory out of word splitting, even when it contains glob syntax.
SCHEMA_NAMES="$(LC_ALL=C sh -c '
  for src in "${1}"/*.schema.json; do
    [ -e "$src" ] || [ -L "$src" ] || continue
    name=${src##*/}
    case "$name" in *[!A-Za-z0-9._-]*) echo "invalid payload schema basename" >&2; exit 1 ;; esac
    printf "%s\n" "$name" || exit 1
  done
' sh "$EDIKT_TEMPLATES/schemas")" || { echo 'payload schemas UNMEASURED: could not list schemas' >&2; exit 1; }
SCHEMA_EXPECTED="$(printf '%s\n' "$SCHEMA_NAMES" | awk 'NF {n++} END {print n+0}')"
schema_ifs_set="${IFS+x}"
schema_saved_ifs="${IFS-}"
IFS='
'
for name in $(printf '%s\n' "$SCHEMA_NAMES"); do
  src="$EDIKT_TEMPLATES/schemas/$name"
  [ -f "$src" ] || continue
  schema_count=$((schema_count+1))
  dst=".edikt/schemas/$name"
  if [ ! -f "$dst" ]; then
    schema_action=installed
  elif ! cmp -s "$src" "$dst"; then
    schema_action=refreshed
  else
    continue
  fi
  if [ "${MAINTENANCE_MODE:-apply}" = detect ]; then
    MAINTENANCE_PENDING=1
    printf '%s\n' "  · Schema           will be $schema_action: $name"
  else
    mkdir -p .edikt/schemas || exit 1
    cp "$src" "$dst" || exit 1
    UPGRADE_CHANGED=1
    printf '%s\n' "  ✓ Schema           $schema_action $name (reconciled against the payload)"
  fi
done
if [ "$schema_ifs_set" = x ]; then IFS="$schema_saved_ifs"; else unset IFS; fi
[ "$schema_count" -eq "$SCHEMA_EXPECTED" ] || { printf 'payload schemas UNMEASURED: processed %s of %s listed schemas\n' "$schema_count" "$SCHEMA_EXPECTED" >&2; exit 1; }
[ "$schema_count" -gt 0 ] || { echo 'payload schemas UNMEASURED: payload contains no schemas' >&2; exit 1; }
if [ "${MAINTENANCE_MODE:-apply}" = detect ]; then
  maintenance_record_evaluation payload-schema-maintenance || exit $?
  MAINTENANCE_EVALUATED=$((MAINTENANCE_EVALUATED+1))
fi
```

A project copy that differs from the payload is refreshed, not kept: the old lazy `test -f || cp` bootstraps in the artifact commands never refreshed, so a stale copy outranked the payload for the extractor and doctor. Those bootstraps are gone; this step and `/edikt:init` are the only writers of `.edikt/schemas/`.

### 6. Post-Upgrade — record the confirmed version, then gated work

On the work path, enter after Step 4's affirmative confirmation and successful
application of the selected Step 5 work. On the no-work path, enter only the
read-only reports (including the wording report) and final result; skip the
pin writer and deferred writes.

#### Record the version

Update `edikt_version` even if no other changes were applied. The following
block is the only pin writer in this command. It refuses without confirmation;
keep the original `PROJECT_VERSION` for the result comparison. If this fails,
stop: no gated work may run and no completion may be reported.

```bash
# edikt-test-block: confirmed-version-pin
# Inputs: UPGRADE_CONFIRMED, INSTALLED_VERSION. Output: POST_PIN_READY.
POST_PIN_READY=0
[ "${UPGRADE_CONFIRMED:-no}" = yes ] || { echo "upgrade not confirmed — version left unchanged" >&2; exit 1; }
printf '%s\n' "$INSTALLED_VERSION" | grep -qE '^[A-Za-z0-9][A-Za-z0-9._+-]*$' || { echo "invalid installed version" >&2; exit 1; }
pin_tmp="$(mktemp .edikt/config.yaml.upgrade.XXXXXX)" || exit 1
if ! awk -v version="$INSTALLED_VERSION" '
  NR==FNR { if ($(0) ~ /^edikt_version:/) pinned=1; next }
  FNR==1 { leading=1 }
  /^edikt_version:/ { print "edikt_version: " version; next }
  {
    if (!pinned && leading && $(0) !~ /^#/) {
      print "edikt_version: " version; leading=0; inserted=1
    }
    print
  }
  END { if (!pinned && !inserted) print "edikt_version: " version }
' .edikt/config.yaml .edikt/config.yaml > "$pin_tmp"; then
  rm -f "$pin_tmp"; exit 1
fi
if cmp -s .edikt/config.yaml "$pin_tmp"; then
  rm -f "$pin_tmp"
else
  mv "$pin_tmp" .edikt/config.yaml || { rm -f "$pin_tmp"; exit 1; }
  UPGRADE_CHANGED=1
fi
POST_PIN_READY=1
```

#### Deferred wording report and migration cases

Now resolve the saved Step 1.5b report. If that step handed off to
`/edikt:migrate` instead, leave its hand-off in the summary; do not invent a v3
report or dispatch any of its case actions. Run the wording report once only
when v3 was checked and applied:

```bash
# edikt-test-block: post-pin-rule-check
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
# Inputs: POST_PIN_READY, V3_CHECKED. Output: UPGRADE_NOTES on an unreadable report.
[ "${POST_PIN_READY:-0}" = 1 ] || { echo "version not recorded — gov check-rules still owed" >&2; exit 1; }
if [ "${V3_CHECKED:-0}" = 1 ]; then
  if EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" gov check-rules; then
    :
  else
    UPGRADE_NOTES=1
    echo 'Wording report still owed: /edikt:upgrade (gov check-rules); run again after repairing the error above.'
  fi
fi
```

Show findings and the count line verbatim. Exit 0 means the report ran, even
when it has advisory findings; exit 2 means no corpus could be read. Set
`UPGRADE_NOTES=1` for findings; advisory work never blocks the rest of the
upgrade. Read the report as text, never parse binary output for shell control.

#### Case: clean

Every anchor located exactly once; the rule has its id and needs no repair. Show
that the preview ran and explain that clean rules are omitted from its report.
No corrective command is needed.

#### Case: quote-not-found

An anchor no longer locates in the source. The rule was carried forward with its
id and approvals and shows as a `rule-source-missing` doctor WARNING until its
quote locates again; this warning alone never makes `gov compile --check` red.
Show the carried rule, its quote, and the source sentence to the user first.
After reading the sentence together, run the record's per-artifact compile:
`/edikt:adr:compile <record-path>`, `/edikt:invariant:compile <record-path>`, or
`/edikt:guideline:compile <record-path>` according to its kind (one command for
that record). Re-extraction clears the warning when the quote locates again.

#### Case: quote-ambiguous

An anchor locates more than once. The rule was carried forward with its id and
approvals and shows as a `rule-source-missing` doctor WARNING until its quote
locates again; this warning alone never makes `gov compile --check` red.
Show the repeated quote and its source matches, and read the intended sentence
with the user first. A longer quote that uniquely locates the sentence is the fix;
run the record's one per-artifact compile to re-extract it with that longer quote:
`/edikt:adr:compile <record-path>`, `/edikt:invariant:compile <record-path>`, or
`/edikt:guideline:compile <record-path>` according to its kind.

#### Case: no-source-sentence

This rule has a fallback excerpt or a preserved migration skeleton; the next
compile re-extracts it. Show its current text and source record first, then run
one per-artifact compile for its kind: `/edikt:adr:compile <record-path>`,
`/edikt:invariant:compile <record-path>`, or `/edikt:guideline:compile <record-path>`.

#### Case: rule-id-duplicate

Two rules in a sidecar share an id. Show the duplicate id and affected rules
first, then run `edikt gov compile` using the resolved binary:

```bash
# edikt-test-block: post-pin-duplicate-repair
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
[ "${POST_PIN_READY:-0}" = 1 ] || { echo "version not recorded — gov compile still owed" >&2; exit 1; }
EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" gov compile --skip-verify
```

Show each printed `renumbered` line verbatim so the
user can review which identity changed.

#### Case: check-rules

The report compares rule wording with its source: polarity, modal strength,
unsupported absolute qualifiers, dropped scope markers, uncovered modal
sentences, and a per-record count of directives without a rule sentence.
Show the record, rule id, current wording and source quote before remediation.
Fix findings one at a time with `/edikt:gov:reextract <id>`. This explicit
retranslation keeps a paired rule's id; changed text drops and names its pins,
while byte-identical text keeps them. Review the resulting diff and each dropped
pin with the user before any owner approval. An unpaired `not-modal` rule stays;
removal still needs the existing owner removal process and a stated reason.

Any case action that is declined, deferred or fails stays in the final summary
as **still owed**, with its record/id and exact slash command from the case
above. Do not call it done merely because the version was recorded. Every
per-artifact compile and re-extraction action is after this pin write, including
its internal `phasea` and `util` calls; retain their own confirmation rules.

#### Stale phasea plans

Run after the pin was recorded, using the resolved binary. An unconsumed plan
written by an older schema cannot be verified by this binary. Observe filesystem
removals to track work; never parse the binary's printed report to decide.

```bash
# edikt-test-block: stale-plan-maintenance
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
case "${MAINTENANCE_MODE:-apply}" in
  detect) : ;;
  apply) [ "${POST_PIN_READY:-0}" = 1 ] || { echo "version not recorded — phasea prune-stale still owed" >&2; exit 1; } ;;
  *) echo 'invalid maintenance mode' >&2; exit 1 ;;
esac
if [ -e .edikt/state/phasea ]; then
  [ -d .edikt/state/phasea ] && [ -r .edikt/state/phasea ] &&
    [ -x .edikt/state/phasea ] || { echo 'stale plans UNMEASURED: directory unavailable' >&2; exit 1; }
fi
# Keep unmatched globs local to Bash, including when invoked from zsh.
edikt_upgrade_count_plans() {
  bash -c '
    shopt -s nullglob dotglob
    count=0
    for plan in .edikt/state/phasea/*.plan.json; do
      [ ! -e "$plan" ] || count=$((count+1))
    done
    printf "%s\n" "$count"
  '
}
plan_count_before=$(edikt_upgrade_count_plans) || { echo 'stale plans UNMEASURED: could not count plans' >&2; exit 1; }
if [ "${MAINTENANCE_MODE:-apply}" = detect ]; then
  if [ "$INSTALLED_VERSION" != "$PROJECT_VERSION" ]; then
    # The version difference already requires confirmation. Do not invoke a
    # gated verb at the old pin, including when it is below the floor.
    MAINTENANCE_PENDING=1
    echo '  · Stale plans      detection deferred until the confirmed version is recorded'
  else
    stale_plan_rc=0
    EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" phasea prune-stale --dry-run || stale_plan_rc=$?
    case "$stale_plan_rc" in
      0) : ;;
      10) MAINTENANCE_PENDING=1 ;;
      *) printf '%s\n' "stale plans UNMEASURED: prune-stale --dry-run exited $stale_plan_rc; cleanup still owed" >&2; exit "$stale_plan_rc" ;;
    esac
  fi
elif EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" phasea prune-stale; then
  plan_count_after=$(edikt_upgrade_count_plans) || { echo 'stale plans UNMEASURED: could not count plans' >&2; exit 1; }
  [ "$plan_count_before" -eq "$plan_count_after" ] || UPGRADE_CHANGED=1
else
  UPGRADE_FAILED=1
  echo 'Stale-plan cleanup still owed: /edikt:upgrade (phasea prune-stale); run again after repairing the error above.'
fi
if [ "${MAINTENANCE_MODE:-apply}" = detect ]; then
  maintenance_record_evaluation stale-plan-maintenance || exit $?
  MAINTENANCE_EVALUATED=$((MAINTENANCE_EVALUATED+1))
fi
```

Report each removal as printed, or `no stale plans found`. A consumed plan and
a current-schema plan remain untouched. A failed cleanup is incomplete work,
never an already-current result.

On matching versions, detect mode calls `prune-stale --dry-run`, which uses the
removal pass's own predicate without writing. Only exit 0 means no cleanup;
10 means pending removals. Any other exit leaves the control UNMEASURED and
fails the preview, so it cannot yield an already-current result. Never parse
the printed report or infer schema currency from an unexecuted prune. On a
version change, defer the gated call until the confirmed pin is recorded;
the version difference already requires confirmation.

#### Remaining post-upgrade reports

1. Check if linter configs exist and linter rules are outdated (template mtime > linter rule mtime):
   ```
   Linter configs found. Run /edikt:sync to regenerate linter rules.
   ```

2. **Project templates:** not reported here — `edikt doctor` names any missing template and its remedy. Leave the user in control: never auto-run `/edikt:init`.

3. **Report linked worktrees, do not touch them.** A linked git worktree (`.claude/worktrees/<name>/` or any other `git worktree` checkout of this repo) carries its own independent `.edikt/` state — its own sidecars, its own compiled governance, its own `edikt_version`. This upgrade only ever touches the current working tree. Detect worktrees and report what's found, without traversing into them:

   ```bash
   git worktree list --porcelain 2>/dev/null | awk '/^worktree /{print $(2)}' | tail -n +2
   ```

   For each linked worktree path found, check whether it has `.edikt/config.yaml` and read its `edikt_version` (same `readPinnedVersion`-style read as Step 0a, applied to `<worktree>/.edikt/config.yaml`). If present and older than the version just installed here, report:
   ```
   ⚠ N linked worktree(s) found with older governance, not upgraded by this run:
     .claude/worktrees/comments-ux-landing — edikt_version {old}, this checkout is now {new}
   Run /edikt:upgrade from inside each worktree to bring it current. Working in a
   stale worktree with no staleness signal is easy to miss — this is that signal.
   ```

   Do not traverse into a worktree, do not run any migration or compile step there, and do not refuse to complete this upgrade because linked worktrees exist. Worktrees are a routine part of this project's workflow, not an edge case — silently ignoring them (no report) previously left a worktree's governance arbitrarily stale with nothing telling the person working there. Reporting and leaving the decision to the user, rather than reaching into a checkout this command was not invoked from, matches how `edikt doctor` handles the analogous dual-hook-registration case: detect, offer, never act unprompted outside the scope you were invoked in.

#### Final governance compile — last upgrade operation

After the version is recorded and all work and reports above finish, run this once on the confirmed work path, immediately before the final result. This is the last upgrade operation; Step 7 is a separate optional follow-on. The no-work path still skips deferred writes. Use the resolved binary and show its output verbatim, including any `renumbered` lines. This refreshes the compiled governance and `AGENTS.md` when Codex is configured. Do not treat an earlier duplicate-id repair as this final refresh.

```bash
# edikt-test-block: post-pin-final-compile
if [ -z "${EDIKT_BIN:-}" ]; then
  if [ -x ".edikt/bin/edikt" ]; then EDIKT_BIN=".edikt/bin/edikt"
  elif command -v edikt >/dev/null 2>&1; then EDIKT_BIN="edikt"
  else EDIKT_BIN=""; fi
fi
[ "${POST_PIN_READY:-0}" = 1 ] || { echo "version not recorded — gov compile still owed" >&2; exit 1; }
if EDIKT_INVOKER=/edikt:upgrade "$EDIKT_BIN" gov compile --skip-verify; then
  :
else
  FINAL_COMPILE_RC=$?
  UPGRADE_FAILED=1
  printf 'Final governance compile still owed (exit %s): EDIKT_INVOKER=/edikt:upgrade "%s" gov compile --skip-verify\n' "$FINAL_COMPILE_RC" "$EDIKT_BIN"
fi
```

A non-zero compile means **UPGRADE INCOMPLETE**; list its printed command as **still owed** in the summary. Never report success over it or enter Step 7. Keep the in-progress marker cleanup on this error path too.

#### Final result — the only already-current decision

First finish every
   Step 5 and Step 6 pass above (detect mode suffices for writes on the no-work
   path), including the compile schema note, linter check and linked-worktree
   report. A new maintenance pass must support the preview through its
   `*-maintenance` tag, as well as applying after confirmation. Set
   `UPGRADE_NOTES=1` for any schema/linter/worktree note or still-owed case.
   Carry forward all results from earlier tool calls, then run:

```bash
# edikt-test-block: already-current-result
# Inputs: original PROJECT_VERSION, INSTALLED_VERSION and the accumulated results.
ALREADY_CURRENT=0
NOOP_WITH_NOTES=0
if [ "$INSTALLED_VERSION" = "$PROJECT_VERSION" ] &&
   [ "$UPGRADE_CHANGED" = 0 ] && [ "$UPGRADE_NOTES" = 0 ] && [ "$UPGRADE_FAILED" = 0 ]; then
  ALREADY_CURRENT=1
  printf '%s\n' "✅ Already up to date (edikt $INSTALLED_VERSION) — nothing to upgrade."
elif [ "$INSTALLED_VERSION" = "$PROJECT_VERSION" ] &&
     [ "$UPGRADE_CHANGED" = 0 ] && [ "$UPGRADE_NOTES" = 1 ] && [ "$UPGRADE_FAILED" = 0 ]; then
  NOOP_WITH_NOTES=1
  echo 'No upgrade changes applied; notes require attention (exit status 0).'
fi
```

On `ALREADY_CURRENT=1`, print the two saved extraction-contract reports as
required by Step 1 and clean up the in-progress marker before stopping.

On `NOOP_WITH_NOTES=1`, ask no question and do not print "Already up to date".
List every accumulated advisory, hand-off, unmeasured-control note and still-owed
case with its remedy, print the saved extraction-contract reports, clean up the
in-progress marker and stop with exit status **0**; do not enter Step 7 or the
changed-run templates below. For example:

```
No upgrade changes applied; notes require attention (exit status 0).
  · {note or unmeasured control} — {exact remedy}
{saved extraction-contract reports and any fixed fallback line}
```

Otherwise show the results below. If any pass failed, report **UPGRADE INCOMPLETE** and
name every still-owed command; do not print **UPGRADE COMPLETE** or run Step 7.

If only `edikt_version` was added (everything else was already current):
```
UPGRADE COMPLETE
─────────────────────────────────────────────────────
Version:     {old or "unset"} → {new}
Hooks:       ✓ up to date
Agents:      ✓ up to date
Rule packs:  ✓ up to date

Commit to record the version:
  git add .edikt/config.yaml && git commit -m "chore: set edikt_version to {new}"

Run /edikt:doctor to verify governance health.

{If docs/architecture/assumptions.md exists:}
💡 Model capabilities may have changed. Review docs/architecture/assumptions.md
   to re-test harness assumptions.

WHAT'S NEW in {new}
─────────────────────────────────────────────────────
{content of the most recent changelog section from ~/.edikt/CHANGELOG.md}
─────────────────────────────────────────────────────

Next: Run /edikt:doctor to verify governance health.
```

If changes were applied:
```
UPGRADE COMPLETE
─────────────────────────────────────────────────────
Version:     {old} → {new}
Hooks:       4 updated
Agents:      2 updated, {N} preserved (still stamped edikt_template_version {old or earlier} — unchanged since last write, not upgraded)
Rule packs:  2 updated (1 skipped — manually edited)
Config:      1 addition (artifacts: block)
CLAUDE.md:   sentinels migrated to visible format

Commit these changes to share the upgrade with your team:
  git add .claude/ .edikt/config.yaml && git commit -m "chore: upgrade edikt to {new}"

Run /edikt:doctor to verify governance health.

{If docs/architecture/assumptions.md exists:}
💡 Model capabilities may have changed. Review docs/architecture/assumptions.md
   to re-test harness assumptions.

WHAT'S NEW in {new}
─────────────────────────────────────────────────────
{content of the most recent changelog section from ~/.edikt/CHANGELOG.md}
─────────────────────────────────────────────────────

Next: Run /edikt:doctor to verify governance health.
```

**`edikt_template_version` is write-provenance, not a currency claim.** It records when a file was last generated by this upgrade flow — the fast-preserve path (Step 2c, "Template has not moved. Any on-disk difference is a user edit. Do not touch the file.") intentionally does not write it, so a preserved agent keeps whatever version stamped its last real write. This is deliberate and fails safe: stamping the new version onto unreviewed old-era content would make that agent invisible to a future template-moved comparison. Never summarize an upgrade run as "all agents stamped {new}" — say how many were updated and how many were preserved, as above; a preserved count with an unchanged stamp is the correct, honest result, not a partial failure.

### 7. Offer re-extraction (optional, after everything above completes)

**This is an offer, not a dispatch.** `/edikt:gov:reextract` (DESIGN-QUESTIONS-2026-08-16.md
Q3) stays exactly what its own frontmatter says: manual, opt-in, never
invoked automatically by this or any other flow. What changes here is that
this command now *tells the user it exists*, with real numbers, instead of
requiring them to already know its name — closing the discoverability gap
that otherwise means a release's extraction-quality improvement reaches
almost nobody. Nothing is dispatched in this step without an explicit yes.

Repeat 0y in the same shell call to supply the resolved launcher.
Run after Step 6's completion output, only if the upgrade itself succeeded
(don't offer a follow-on when the run above failed or is incomplete):

<!-- contract-report:upgrade-step7:start -->
```bash
EDIKT_INVOKER=/edikt:upgrade "${EDIKT_BIN:-edikt}" gov reextract --status --json
```
<!-- contract-report:upgrade-step7:end -->

If the binary is absent, or the status check fails, or `eligible` is `0`,
say nothing further — this is a silent skip, not a warning; an empty offer
would be noise on every project that's already current.

**If `contract_validated` is `false`, DO NOT OFFER. Report the block instead.**
The same field the dispatcher refuses on rides in this JSON, so the offer and
the dispatch cannot disagree — they did, and a user found it: `--status`
reported `eligible 87` while every dispatch of those 87 refused outright, and
this step offered the work with no hint it would be. Print this and go no
further; there is no question to ask, because there is no answer that would
start anything:

```
⚠ N artifact(s) are on an earlier extraction contract, and re-extraction is
  BLOCKED on this build — the shipped extraction contract has not been proven
  on the frozen fixture set.
  <dispatch_blocked_reason, verbatim>
  Nothing to do here: this needs a build whose extractor contract is recorded
  as validated. Do not pass --skip-fixture-proof to get past it.
```

If `eligible > 0` **and** `contract_validated` is `true`, print, using
`--status`'s real numbers (not a guess):

```
📋 N artifact(s) on an earlier extraction contract than what's installed.
   Re-extracting refreshes their sidecar content through the current
   contract — separate from the schema/version work above, and entirely
   optional. Estimated cost: roughly N * ~4 minutes (EXP-006 median),
   less in parallel. Nothing lands without your explicit review per
   artifact.
```

<!-- stop: offer-reextract -->
Ask via `AskUserQuestion`: "Run /edikt:gov:reextract now?" (yes / no /
remind me later — all three are terminal for this step, none block
completion of the upgrade already reported above). With no human to answer,
take the declared default (`no`): the upgrade already reported above stands,
nothing is dispatched, and the answer is recorded as taken by default rather
than given.

- **yes** — invoke `/edikt:gov:reextract` with no arguments (full corpus).
  That command owns its own dispatch-and-review flow from here; this step
  ends once it's invoked.
- **no** or **remind me later** — end the upgrade run here. Do not repeat
  the offer within the same session; the user can run
  `/edikt:gov:reextract` directly whenever they want, and the next
  `/edikt:upgrade` invocation will offer again if artifacts are still
  eligible then.
