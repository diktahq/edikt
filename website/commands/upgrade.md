# /edikt:upgrade

Upgrade edikt in this project — hooks, agents, and rule packs — using the provenance-first flow. Detects what actually changed vs what you customized, and presents a 3-way diff when both sides diverged.

## Usage

```bash
/edikt:upgrade
/edikt:upgrade --offline
```

| Argument | Description |
|----------|-------------|
| (none) | Checks for updates, then upgrades the project |
| `--offline` | Skip the remote version check (air-gapped environments) |

## Version check

Before upgrading the project, edikt checks if a newer version is available on GitHub. Three outcomes:

- **Newer version available** — shows the install command and stops. You update globally first, then re-run upgrade.
- **Up to date** — proceeds silently to the project upgrade.
- **No network** — warns and continues with the installed version.

```text
📦 edikt v1.0.0 is available (you have v0.9.1).

  Update now:
    curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash -s -- --ref v1.0.0

  Then re-run /edikt:upgrade to apply changes to this project.
  To skip this check: /edikt:upgrade --offline
```

This ensures project upgrades always use the latest templates. Skip with `--offline` for air-gapped or CI environments.

## The problem it solves

When you install a new version of edikt (`curl ... | bash`), your global templates are updated but existing projects are not. Each project has its own `.claude/settings.json` (hooks) and `.claude/agents/` (agent templates) that were generated at init time and don't update automatically.

`/edikt:upgrade` bridges that gap. It compares what's installed in your project against the current templates and shows you exactly what would change — before touching anything.

## What it upgrades

**Hooks** (`.claude/settings.json`)
- SessionStart: add git-awareness — surfaces relevant agents based on what changed since last session
- PostToolUse: add auto-format hook (gofmt, prettier, black, rubocop, rustfmt)
- Stop: add doc gap and security signal detection
- PreCompact: add `/edikt:session` reminder

**Agent templates** (`.claude/agents/`)
- Updates edikt-managed agents to latest template versions
- Never touches agents marked with `<!-- edikt:custom -->` in the file
- Never touches agents listed under `agents.custom` in `.edikt/config.yaml`
- Records an optional agent you decline under `agents.declined` and does not offer it again. An `agents.custom` entry with no agent file, written by 0.9.1 for a declined agent, is moved to `agents.declined` and reported
- Never touches user-created agents (no matching edikt template)

**Rule packs** (`.claude/rules/`)
- Updates outdated rule packs (same logic as `/edikt:gov:rules-update`)
- Installs a rule pack named under `rules:` in `.edikt/config.yaml` that is missing from `.claude/rules/`, and lists it in the summary first. Remove its entry from `rules:` to keep it out. An empty `rules:` installs nothing
- Never touches manually edited files (no `<!-- edikt:generated -->` marker)
- Never touches custom rules not in the edikt registry

## Safe by design

- **Shows a diff summary before applying** — you see exactly what changes
- **Asks for confirmation** — apply all, cancel, or select sections individually
- **Never overwrites customizations** — manually edited agents and rules are skipped
- **Never removes user-added hooks** — only updates edikt-managed hook entries
- **Additive for missing hooks** — if PostToolUse is missing, it's added without touching the rest

## Protecting customized agents

Two mechanisms tell upgrade to skip an agent:

**File marker** — add `<!-- edikt:custom -->` anywhere in the agent file:

```yaml
---
name: dba
description: "..."
<!-- edikt:custom -->
tools:
  - Read
  - Grep
---
```

**Config** — list agents in `.edikt/config.yaml`:

```yaml
agents:
  custom:
    - dba              # skip on upgrade
    - my-team-reviewer # not from edikt templates
```

Config takes precedence over the file marker. Both protect the agent from upgrade.

## Output

```text
EDIKT UPGRADE
─────────────────────────────────────────────────────
Hooks (.claude/settings.json)
  ⬆  SessionStart   — add git-awareness
  ⬆  PostToolUse    — missing, will add auto-format hook
  ✓  PreToolUse     — up to date

Agents (.claude/agents/)
  ⬆  dba.md        — template updated
  ✓  architect.md  — up to date
  ✓  sidecar-extractor.md — up to date
     Extraction contract (installed now): extraction contract v11 is REJECTED in this build's validation record: sidecars it writes may drop or merge rules, so review each one against its prose
     Extraction contract (template): extraction contract v11 is REJECTED in this build's validation record: sidecars it writes may drop or merge rules, so review each one against its prose
     Compiling a sidecar for a new or edited artifact still works; review the result. Whether re-extraction is available: edikt gov reextract --status
  —  security.md   — custom, skipped

Rule packs (.claude/rules/)
  ⬆  go.md          1.0 → 1.2
  —  my-custom.md   — custom, skipped

─────────────────────────────────────────────────────
Apply these upgrades? (y/n/select)
```

<!-- contract-report:website-upgrade:start -->
The two `Extraction contract` lines tell you, before you answer the question, what state the extraction contract is in for the extractor installed in your project now and for the template this version ships. The project ends up with the template's when this run installs or replaces its extractor, and keeps the installed one when its extractor is custom, preserved or skipped. They print on every run that reaches this summary, including when the extractor itself is up to date. A major-version jump never reaches the summary: it stops and sends you to the installer. A minor-version jump updates edikt itself before the summary is shown. When either line is not validated, or could not be measured, one more line says that compiling a sidecar for a new or edited artifact still works and points at `edikt gov reextract --status`, which says whether re-extraction is available. A line that says the state could not be measured ends with what to do about it; the command shows it to you in full and does not make the repair itself, because changing an agent file is your decision. When both are validated, nothing follows them. The first upgrade from 0.9.0 does not show the lines, because that run uses the 0.9.0 command body already loaded; they appear from the next run.
<!-- contract-report:website-upgrade:end -->

## What's new

After every upgrade, edikt shows the release notes for the new version — the relevant section from the changelog — so you know what changed without having to look it up:

```text
WHAT'S NEW in 0.2.0
─────────────────────────────────────────────────────
{changelog content for this release}
─────────────────────────────────────────────────────
```

This appears whether or not actual changes were applied — if the project was already up to date, you still see the notes for the current version.

## Sharing upgrades with your team

After upgrading, commit the changes:

```bash
git add .claude/ && git commit -m "chore: upgrade edikt to latest"
```

Your team gets the upgrade on next pull — no manual steps needed.

## Provenance-first upgrade

v0.6.0 replaced the hash-diff classifier with a provenance-first upgrade flow. Every generated file now carries `edikt_template_hash` (MD5 of the source template before substitution). On upgrade:

| Situation | Action |
|---|---|
| Template unchanged (`stored_hash == current_hash`) | Silent skip — your file is fine |
| Template changed, you didn't edit | Auto-apply — you never touched it |
| Template changed AND you edited | 3-way diff prompt — you decide |
| File has `<!-- edikt:custom -->` | Always skip, regardless of template changes |
| File has no `edikt_template_hash` (pre-v0.6.0) | Legacy classifier (v0.4.3 diff heuristic) |

The edikt block in `CLAUDE.md` follows the same rule: a block that still equals what an earlier edikt template produced is updated without asking, and a block you have edited asks first.

## Pinning only

The last step of an upgrade is bumping this project's pin. `/edikt:upgrade` does it for you as part of the full flow — but you can run just that step on its own.

**`/edikt:upgrade-pin` updates this project's `.edikt/config.yaml` `edikt_version:` field to match the currently active edikt install.** All other config content is preserved byte-for-byte.

Use it when you see the warning:

```
warn: this project pins edikt X.Y.Z but the active version is A.B.C
      Run `edikt upgrade-pin` inside the project to update the pin.
```

### Synopsis

```bash
/edikt:upgrade-pin
```

Per the principle that slash commands are the primary user surface, invoke `/edikt:upgrade-pin` rather than calling `edikt upgrade-pin` directly. The binary remains discoverable via `edikt --help`.

### How it works

1. **Config guard.** If no `.edikt/config.yaml` exists in the current directory or any ancestor, the command stops and points you at `/edikt:init`.
2. **Confirm current state.** Compares `edikt version` (the active install) against the `edikt_version:` the project pins. If they already match, it reports "already aligned" and stops.
3. **Run the pin update.** Invokes `edikt upgrade-pin`, which walks up from the current directory to find `.edikt/config.yaml`, updates or appends the `edikt_version` field, and exits 0. Every other line in the file is left untouched.
4. **Verify and stage.** Surfaces `git diff .edikt/config.yaml` so you can confirm only `edikt_version` changed, and suggests a focused commit such as `chore(edikt): pin to vX.Y.Z to match installed launcher`.

### When to run the pin on its own

- After installing a new edikt version that changes the launcher (e.g. v0.4.x → v0.6.x), once you've decided to adopt it in this project.
- After running the full upgrade flow above, to align the project pin with what's actually loaded.
- When a teammate bumped the active version but the committed `.edikt/config.yaml` is stale.

### When not to run it

- If you intentionally pin this project to an older version (e.g. you need v0.4.x behavior while the active install is v0.6.x). In that case run `edikt use <pinned-version>` to switch the active install down to match instead.

### Notes

- This does only the last step of an upgrade — bumping the pin. The full upgrade flow (check for a newer release → migration check: hand off to `/edikt:migrate` when anything needs lifting, otherwise preview and apply `edikt migrate to-v3` → update hooks/agents/CLAUDE.md → bump pin) is what the rest of this page describes.
- If `bin/edikt` is missing, bootstrap it by running `/edikt:upgrade` in Claude Code first.

Related: [`/edikt:config`](/commands/config) views and changes `.edikt/config.yaml`; [`/edikt:doctor`](/commands/doctor) surfaces the version-pin drift warning.

## Rollback

After upgrade, revert the payload to the previous version:

```bash
edikt rollback
```

This is a launcher-level operation, not a command. See [Payload version management](../guides/upgrading.md#payload-version-management).

## v0.6.0 sidecar migration

An artifact needs migrating when its `.md` still carries a legacy in-body `[edikt:directives:start]` block, or when the sidecar beside it is still `schema_version: 1`. That is a fact about the file, not about a version pair, so the check runs on every `/edikt:upgrade`.

The upgrade does not migrate. It runs `edikt migrate lift --dry-run` as a scanner and prints the plan verbatim. When the plan lists anything to lift or to convert, it prints a hand-off screen and continues with the rest of the upgrade:

```text
⬆  Migration — {n} artifact(s) carry a legacy in-body block or a v1 sidecar

   This upgrade does not migrate them. Nothing was changed.
   Next: /edikt:migrate   (the plan above; lift → verify → recompile, with the dry-run gate)

   Until then, /edikt:gov:compile refuses per artifact on the blocks it finds, and doctor reports them.
```

If the scanner itself exits non-zero, the upgrade reports that schema currency was not checked and never prints "nothing to migrate"; the remedy is the binary, not the project.

When the plan lists nothing to lift, the upgrade previews `edikt migrate to-v3 --dry-run` and then applies `edikt migrate to-v3` (stable rule identities: ids, counters and manual-directive objects; existing text and approvals survive). An already-v3 corpus is a no-op. Exit 0 or 1 from either run means it ran; any other exit stops the upgrade. The upgrade then walks the reported cases and runs the advisory `edikt gov check-rules` report once. See [`edikt migrate to-v3`](/commands/migrate#edikt-migrate-to-v3) for the cases and exit codes.

There is no double-parser window. `/edikt:gov:compile` refuses with an actionable error while in-body blocks are still present.

The full two-phase model is in [`/edikt:migrate`](/commands/migrate). The walkthrough is in [Sidecar Migration](/guides/sidecar-migration).

## Natural language triggers

- "upgrade edikt"
- "update edikt hooks"
- "my edikt hooks are outdated"
- "update to latest edikt"
