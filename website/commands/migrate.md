# edikt migrate

The migration commands cover legacy in-body blocks and v1 single-anchor sidecars (`lift`), and stable rule identities (`to-v3`). Run `lift` before `to-v3`; each migration is idempotent. There is no separate `to-v2` command: `lift` converts v1 sidecars in the same pass.

## edikt migrate lift {#edikt-migrate-sidecars}

`edikt migrate sidecars` is accepted as a deprecated alias of `edikt migrate lift`; the two run the same code.

One-shot, mandatory migration to the sidecar format. Reads every governance `.md` (ADRs, Invariant Records, guidelines) and **structurally strips** the in-body `[edikt:directives:start]` block into a co-located `<artifact>.edikt.yaml` sidecar in the current `gov-sidecar.v2` shape. Any v1-shaped sidecar already on disk is converted to v2 in the same pass (see [v1 sidecars](#edikt-migrate-to-v2)). The sidecar is a skeleton — `topic: needs-extraction`, empty `directives: []`, with the legacy block's contents preserved verbatim under a transient `migration_preserved:` field. How they are preserved depends on whether the block parses: recognised shapes come back as structured lists, and a block the parser cannot read comes back as raw prose under `raw_body`. Either way nothing in the block is discarded. Canonical directive content is produced by `/edikt:gov:compile` afterwards (Phase B). After migration, `/edikt:gov:compile` reads sidecars only — there is no double-parser window.

`/edikt:upgrade` does not apply the lift. It runs `edikt migrate lift --dry-run` as a scanner and, when the plan lists anything to lift or convert, prints a hand-off screen pointing to `/edikt:migrate` and changes nothing. `/edikt:migrate` carries both phases (structural strip + canonical extraction) as one procedure. Use the binary subcommand directly when scripting CI flows or when you want to rehearse the strip separately. From a script or CI (stdin not a terminal), set `EDIKT_INVOKER=ci`; without it the call is refused with exit 4.

### Usage

```bash
edikt migrate lift --dry-run                 # plan; required first
edikt migrate lift --apply                   # execute the plan
edikt migrate lift --apply --force           # bypass the 24h dry-run gate
edikt migrate lift --dry-run --json          # machine-readable plan
```

`--dry-run` and `--apply` are mutually exclusive — exactly one is required. The command takes no positional arguments.

### Flags

| Flag | Description |
|---|---|
| `--dry-run` | Print the plan; write a gate file at `.edikt/state/migration-dry-run.json` recording the plan timestamp and the artifacts inspected. Idempotent. |
| `--apply` | Execute the plan. Refuses unless a successful `--dry-run` was recorded for this directory in the last 24 hours, or `--force` is set. |
| `--force` | Bypass the 24h dry-run gate. Test/escape hatch — production flows should run `--dry-run` first. |
| `--json` | Emit the dry-run plan or apply summary as JSON on stdout. The progress UI is suppressed when `--json` is set. |
| `--strict` | After the lift, exit 1 on LOST or FACTUAL regressions, exit 2 on DEGRADED, exit 0 if clean. See [Resolving regressions](#resolving-regressions). |
| `--report-json <path>` | Write the regression manifest to this file. Takes a file path; `-` is refused. |
| `--dry-run-output <path>` | With `--apply`, write the schema v1.2 backfill summary as JSON to this path. Also bypasses the 24h dry-run gate. |

### Exit codes

| Exit | Meaning |
|---|---|
| `0` | The plan or the lift ran. With `--strict`: no regressions. |
| `1` | Neither or both of `--dry-run` / `--apply` passed, the dry-run gate refused, an artifact failed to migrate, or a sentinel survived the strip. With `--strict`: LOST or FACTUAL regressions. |
| `2` | With `--strict`: DEGRADED regressions only. |
| `3` | With `--strict` or `--report-json`: the regression manifest could not be built. |
| `4` | Called with stdin not a terminal and no valid `EDIKT_INVOKER` (a slash-command name, `ci` or `bench`). Nothing ran. |

### The 24-hour dry-run window

`--apply` checks the timestamp recorded by the most recent `--dry-run` for the current project. If the timestamp is older than 24 hours (or absent entirely), `--apply` refuses with:

```text
migrate sidecars: --dry-run required first (or pass --force). Run: edikt migrate lift --dry-run
```

The window exists because sidecar generation is destructive on the prose body — the in-body sentinel block is removed atomically with the sidecar write. You should not apply a plan you haven't reviewed today. `--force` exists for CI / test rehearsal flows that have already validated the plan upstream.

The gate file at `.edikt/state/migration-dry-run.json` is local machine state. `.edikt/state/` is gitignored.

### Two-phase migration

The migration is split at a clean architectural boundary. `edikt migrate lift` does structural cleanup only; `/edikt:gov:compile` produces canonical content. Both phases together complete the migration.

#### Phase A — `edikt migrate lift --apply` (pure Go, no LLM)

For every artifact with an in-body sentinel block (whatever shape — v0.5.x-full, v0.5.x-partial, v0.4.3-legacy, pre-v0.4, hand-edited, unknown), Phase A:

1. Parses the in-body block.
2. Writes a skeleton sidecar with `topic: needs-extraction`, empty `directives: []`, and the legacy block's contents preserved verbatim under a transient top-level `migration_preserved:` field.

   When the block parses into a recognised shape, its lists are carried across as lists:

   ```yaml
   migration_preserved:
     schema_detected: "v0.5x-full" | "v0.5x-partial" | "v0.4.3-legacy"
     directives: [...]                # verbatim from sentinel
     manual_directives: [...]
     suppressed_directives: [...]
     reminders: [...]
     verification: [...]
     topic: <legacy>                  # hint, optional
     signals: [...]                   # hint, optional
   ```

   When it does not — a hand-edited block, or any shape the parser does not recognise — there are no lists to carry. The block's text is preserved as-is under `raw_body`, and `schema_detected` reads `unknown`:

   ```yaml
   migration_preserved:
     schema_detected: unknown
     raw_body: |-
       - Services MUST validate all external input at the trust boundary. (ref: <record-id>)
   ```

   `raw_body` is prose, not structure. The extractor reads it as source text to extract rules from, the same way it reads the artifact's own body — it does not copy the lines across as directives. So the rules survive the migration and reach the sidecar through extraction rather than through a mechanical lift.

   The two are mutually exclusive: `raw_body` is written only when no list could be parsed, so a sidecar never carries both.

   ::: warning If you migrated with edikt v0.7.0-rc1 … v0.7.3
   Those builds stripped an unparseable block without preserving it — the sidecar
   recorded `schema_detected: unknown` and nothing else, and the rule text was gone
   from disk while the command reported success. v0.6.x and earlier skipped such
   blocks instead of stripping them and are unaffected. See
   [the upgrade note](/guides/sidecar-migration#recovering-a-block-lost-by-an-earlier-build).
   :::
3. Strips the in-body sentinel block from the parent `.md` (only after the sidecar writes successfully).

After the per-artifact loop, a **post-migration verification step** scans every migrated `.md` and fails the run with a per-file list if any column-0 `[edikt:directives:start]: #` survived. Documentation files that opt out via skip-list (`<!-- edikt:migration:skip -->` or frontmatter `documents_legacy_format: true`) are excluded by design. Recovery is via version control: `migrate lift` does not write a backup of your `.md` files.

When no artifact failed, the same run then converts every v1-shaped sidecar on disk to v2 (see [v1 sidecars](#edikt-migrate-to-v2)).

#### Phase B — `/edikt:gov:compile` (dispatches sidecar-extractor)

Every `migration_preserved`-bearing sidecar is planned as stale (reason `stale-migration-preserved`), and the session dispatches the `sidecar-extractor` agent per artifact; the binary never dispatches a model itself. `/edikt:migrate` runs this fan-out as its Step 3 (`edikt phasea plan`, dispatch, `edikt phasea restore`, `edikt phasea verify`, then `edikt gov compile`). The extractor template carries no migration rules: `/edikt:migrate` appends seven preservation rules to the dispatch of a lifted sidecar only (the "On migration-preserved baselines" block in `commands/migrate.md`):

1. `migration_preserved.directives` → output `directives[]` verbatim (extractor may add new entries derived from prose; MUST NOT drop or rephrase preserved entries).
2. `migration_preserved.manual_directives` → output `manual_directives[]` verbatim.
3. `migration_preserved.suppressed_directives` → output `suppressed_directives[]` verbatim.
4. `migration_preserved.reminders` → output `reminders[]` verbatim (may append from `## Confirmation` / `## Enforcement` prose).
5. `migration_preserved.verification` → output `verification[]` verbatim (same append rule).
6. `migration_preserved.topic` and `.signals` are HINTS; the extractor synthesizes canonical values from prose when the hints don't fit.
7. The extractor MUST NOT include `migration_preserved:` in its output sidecar.

After the dispatch, `edikt phasea verify` runs the **lossless check** per lifted artifact: it compares the `migration_preserved.directives` in the pre-dispatch snapshot against the extractor's output. Any preserved (modality, ref_id, normalized noun-phrase) tuple missing from the output is a loss, recorded as `lossless-loss` (retryable); an artifact whose snapshot carries no preserved directives to compare against is `lossless-unmeasured`, which is not a pass. `phasea verify --on-loss` defaults to `abort`; `--on-loss=accept` records the loss and lets the item pass, and is only for an explicit decision.

`edikt gov compile` keeps the same check for any sidecar that still carries `migration_preserved:` when it runs. Its `--on-loss` flag defaults to `auto`: `abort` when stdin is not a TTY, `accept` otherwise. Compile then **strips `migration_preserved:` from those sidecars deterministically** — steady-state sidecars never carry the transient field.

**All sentinel shapes follow the same code path.** Phase A's schema detection becomes audit metadata only (recorded in `migration_preserved.schema_detected` for diagnostics). No branching, no skip-list for "unknown" shapes — every sentinel becomes `migration_preserved` content for the extractor to interpret.

### Resolving regressions

Strict mode records the losses described above as a machine-readable manifest:

```bash
edikt migrate lift --strict --report-json .edikt/state/migration-strict-report.json
```

`/edikt:migrate` (Step 5, regression-manifest mode) consumes that manifest. It **auto-fixes LOST items by re-extracting the affected artifacts, and writes FACTUAL and DEGRADED items to a worklist for manual review.**

```bash
/edikt:migrate
/edikt:migrate --manifest <path>     # default: .edikt/state/migration-strict-report.json
```

#### How it works

1. **Verify binary presence.** Requires the `edikt` tier-2 helper; refuses and directs you to `edikt install edikt` if absent.
2. **Resolve the manifest.** Uses `--manifest` or defaults to `.edikt/state/migration-strict-report.json`. Without `--manifest`, the command runs `edikt migrate lift --strict --report-json` to produce one — exit 0 means no regressions and the command stops.
3. **Parse and group items by category** — `LOST`, `FACTUAL`, `DEGRADED` — and print a summary count across all affected artifacts.
4. **Auto-regenerate LOST items.** For each unique parent artifact (deduplicated — multiple LOST items from one artifact yield a single call), re-extracts it through its per-artifact compile command (`/edikt:adr:compile`, `/edikt:invariant:compile` or `/edikt:guideline:compile` with the artifact's path), which plans, dispatches, restores and verifies it.
5. **Verify LOST items are resolved.** Re-runs the strict check. Exit 0 means LOST items cleared; non-zero prints the exit code and the output verbatim.
6. **Write FACTUAL and DEGRADED items to a worklist** at a project-local migration review file as a deduplicated checkbox list — these are modality drift and verification abstraction that require human judgement, not auto-regeneration.
7. **Report exit status** — `INCOMPLETE` while any worklist item is unchecked, or `COMPLETE` once all regressions are resolved.

#### What gets auto-fixed vs. flagged

| Category | Meaning | Handling |
|---|---|---|
| `LOST` | A directive, `paths:`, or `scope:` was dropped during migration | Auto-fixed by re-extracting the artifact through its per-artifact compile command |
| `FACTUAL` | Modality drift (e.g. MUST became SHOULD) | Written to the manual-review worklist |
| `DEGRADED` | A verification was abstracted or weakened | Written to the manual-review worklist |

#### Notes

- The binary's output is displayed verbatim and never parsed — only its exit code is inspected.
- After regenerating, run `/edikt:gov:compile` so the refreshed sidecars land in compiled governance.

### Skip list and fence detection

The lift walks `.md` files under the configured decisions, invariants and guidelines directories only. Specs and PRDs are not walked. Within those directories it skips:

- `README.md` and `TEMPLATE.md`
- Retired records: frontmatter `status: superseded…` or `status: deprecated`, a non-empty frontmatter `superseded_by:`, or a body line `**Status:** Superseded by …` / `**Status:** Deprecated`
- Files that opt out of sidecar coverage with frontmatter `sidecar: skip` or a `<!-- edikt:sidecar:skip -->` comment
- Files that opt out of migration with the frontmatter or marker comment shown below
- Any sentinel block inside a fenced code region (` ``` … ``` ` or `~~~ … ~~~`); only document-level blocks are lifted

There is no automatic skip for a file that merely documents the in-body format outside a fence. Opt such a file out by adding either frontmatter key:

```yaml
---
migration: skip
documents_legacy_format: true
---
```

…or by inserting a marker comment at the top of the body:

```markdown
<!-- edikt:migration:skip reason="example block in prose" -->
```

The frontmatter and the marker are read from the first 4 KiB of the file.

### Rollback

Keep the migration in a dedicated commit. Roll back with
`git revert <migration-commit>` to restore the prose and remove the committed
sidecars. Review any untracked migration files separately. If the legacy format
requires the prior payload, select it with `edikt rollback` or `edikt use <prior-version>`;
payload selection alone does not revert project files.

### Idempotency

Re-running `--apply` on an already-migrated project is a no-op. Half-completed migrations resume cleanly — if an LLM resync fails on artifact 8 of 14, fix the issue and re-run; the first 7 are no-ops, work resumes from 8.

## v1 sidecars: converted by lift {#edikt-migrate-to-v2}

There is no `edikt migrate to-v2` command. The conversion it used to perform is part of `edikt migrate lift`, so a project cannot stop between the two steps.

In the same pass as the lift, each governance sidecar's `directives[].source_excerpt` and `prohibitions[].source_excerpt` (the v1 single-anchor shape) is rewritten into the v2 `source_excerpts[]` list, and `schema_version` is bumped to `2`. Pure structural cleanup — no LLM, deterministic, idempotent.

Existing anchors are carried verbatim as the single element of the new list; this conversion never invents a second anchor. Richer multi-anchor grounding only arrives when an artifact is next re-extracted by `/edikt:gov:compile` — not here.

It never writes a parent `.md` file, and edits only the two keys it owns (plus a stale `yaml-language-server $schema` comment pointing at the v1 schema, if present) — human-approved fields (`verify:`, `human_approved_at`, approved `paths:`) are left as they were.

### Usage

The conversion has no flags of its own; it follows the mode `lift` runs in.

```bash
edikt migrate lift --dry-run        # report what would convert, without writing
edikt migrate lift --apply          # convert every v1-shaped sidecar in the same pass as the lift
```

`--apply` is subject to the [24-hour dry-run window](#the-24-hour-dry-run-window). The conversion is skipped when any artifact failed to lift in that run.

### What triggers it

`/edikt:gov:compile`'s Phase A refuses to dispatch the sidecar-extractor while any sidecar in the corpus is still v1-shaped. The extractor writes `gov-sidecar.v2` (`source_excerpts[]`); dispatching against a mixed corpus would convert artifacts one at a time by accident, leaving the corpus in two shapes at once with no record of which is which. If you run `/edikt:gov:compile` before the conversion, it stops before the first dispatch with:

```text
error: refusing to dispatch the extractor — N of M sidecar(s) still carry the v1 single-anchor shape:
  <artifact-id>
  ...
The extractor writes gov-sidecar.v2 (source_excerpts[]). Dispatching now would convert
the corpus one artifact at a time, by accident, leaving it in two shapes at once.
Run `edikt migrate lift` first — it converts every sidecar in one deterministic pass.
```

Run `/edikt:migrate`, or `edikt migrate lift --dry-run` followed by `--apply`, to convert the whole corpus in one pass, then re-run `/edikt:gov:compile`.

### Output

Reports the denominator, not just the hits — "converted 0 of 0" is a broken scan, not a finished migration:

```text
migrate lift: converted <n> of <total> sidecar(s) to v2; <n> already v2, <n> invalid (neither v1 nor v2 — needs manual repair), <n> artifact(s) have no sidecar
  + <artifact-id>
  ! <artifact-id> (<load error>)
```

With `--dry-run` the line reads `would convert` in place of `converted`. A `+` line names a converted sidecar; a `!` line names one that is neither v1 nor v2 and needs manual repair. Artifacts with no sidecar on disk are counted separately rather than erroring or being silently dropped from the count.

## edikt migrate to-v3

Usage: `edikt migrate to-v3 [--dry-run]`, from the project root.

Converts schema-2 governance sidecars to schema 3 without calling an LLM or editing
the parent prose. It adds `.R<n>` ids to directives and prohibitions, wraps manual
rules as `.M<n>` `id`/`text` objects, and writes `next_rule_seq` and
`next_manual_seq`. Existing rule text, anchors, approvals, comments, and unrelated
bytes survive. A schema-3 sidecar is inspected without being rewritten. A sidecar
that is neither schema 2 nor schema 3 is an error (exit 2) that says to run
`migrate lift` first.

`--dry-run` uses the same conversion and validation but writes nothing. Preview
first, then run without the flag to apply. The report is the same in both modes;
clean rules are omitted, so a clean migration can be silent.

| Case | Meaning and next action |
|---|---|
| `clean` | Every quote locates once; no repair needed and no report line printed. |
| `quote-not-found` | A source quote cannot be located. The rule keeps its id and approvals with `carried: true`. Review the rule and source, then run the record's per-artifact compile. |
| `quote-ambiguous` | A quote locates more than once. The rule is carried with its identity and approvals; choose a longer unique source quote and re-extract the record. |
| `no-source-sentence` | A fallback self-quote or preserved migration skeleton needs source extraction. Review the record and run its per-artifact compile. |

For remediation, use `/edikt:adr:compile <record-path>`,
`/edikt:invariant:compile <record-path>`, or
`/edikt:guideline:compile <record-path>` according to the record kind.
Carried or ambiguous rules produce `rule-source-missing` warnings; those warnings
alone do not make `gov compile --check` fail. A non-carried quote found nowhere
is stale and makes that check exit 1.

An `excluded <id> <path>` line is informational: the record is skip-marked or its
status excludes it from active governance. Its sidecar still receives schema-3
identities, but its source cases do not require remediation or cause exit 1.

| Exit | Meaning |
|---|---|
| `0` | Migration or preview ran with no active non-clean cases. Excluded-only and already-v3 corpora can return 0. If no sidecars exist, it explicitly reports nothing migrated and the directories walked. |
| `1` | Migration or preview ran and active source cases need review. Changes may already have been written; this is not a rollback signal. |
| `2` | Usage, configuration, read, validation, or write error. Stop and resolve it; earlier files may already have migrated. |
| `4` | Called with stdin not a terminal and no valid `EDIKT_INVOKER` (a slash-command name, `ci` or `bench`). Nothing ran. |

`/edikt:upgrade` previews and applies this step after the legacy lift check reports
nothing left to lift, then walks the cases above and runs the advisory
[`gov check-rules`](/commands/gov/compile#edikt-gov-check-rules) report once.
Keep the migration diff in its own commit. Roll back with
`git revert <migration-commit>`; payload rollback does not undo project sidecars.

## Natural language triggers

For `lift`:

- "migrate sidecars"
- "upgrade my sidecars"
- "convert legacy ADRs"
- "run the sidecar migration"

For `to-v3`:

- "migrate to v3"
- "add stable rule ids"

## Reference

- [Sidecar Migration walkthrough](/guides/sidecar-migration) — full flow with example output and edge cases
- [Upgrade to v1.0](/guides/upgrading)
- [Sidecar architecture](/governance/sidecar) — sidecar shape and the extractor's role
- [`/edikt:upgrade`](/commands/upgrade) — detects artifacts that need the lift and points to `/edikt:migrate`; previews and applies `migrate to-v3` once nothing is left to lift
- [`/edikt:gov:compile`](/commands/gov/compile) — source review, schema-3 rule identity repair, and the advisory wording report
