# /edikt:gov:compile

Compile accepted ADRs, active invariants, and team guidelines into topic-grouped governance rule files.

The output is four rendered surfaces under `.claude/rules/` (`compile_schema_version: 3`): an always-loaded ambient core (`.claude/rules/governance.md`), per-topic files under `.claude/rules/governance/` loaded when a matching file is edited, a glob-keyed `delivery-map.yaml` recording which directive governs which path and which surface delivers it, and a `manifest.yaml` that proves nothing drifted. A topic file carries every directive of its topic, whether or not the contributing sidecar declares `paths:` — so an empty directive region means a topic with no directives. See [Output structure](#output-structure) below.

In v0.6.0, compile runs in two phases: **Phase A** (resync, conditional, LLM-backed) and **Phase B** (merge, always, deterministic). Phase B preserves a tight latency budget; Phase A has no SLO but emits mandatory progress UI.

## Usage

```bash
/edikt:gov:compile
/edikt:gov:compile --check
/edikt:gov:compile --no-wait
```

## Arguments

| Argument | Description |
|----------|-------------|
| (none) | Run Phase A (if stale) + Phase B + the post-merge directive verify (reported, not enforced); write the ambient core, topic files, delivery map and manifest |
| `--check` | Never writes. Exit 1 with a `stale:` line per stale sidecar, including anchor drift autorepair could fix (reported, not applied). The post-merge verify is skipped (nothing was written). `--trust` is refused with it (exit 2). |
| `--no-wait` | Fail fast (exit 1) instead of waiting on the `.edikt/state/compile.lock` |
| `--skip-verify` | Skip the post-merge directive verify entirely, so not even its report is printed. |

## Two-phase architecture (v0.6.0)

### Phase A — Resync (conditional)

Runs only when one or more sidecars are stale. A non-carried rule is stale when a source quote no longer locates in its parent prose. Body-digest changes are reported separately as advisory body drift; they do not by themselves require extraction.

For every stale sidecar, compile dispatches a goroutine that shells out to the per-artifact `:compile` command. Concurrency is capped at 8 via a semaphore. Failures log to `.edikt/state/compile-errors.log` and don't abort the run; remaining subagents continue.

Progress UI on stderr is mandatory:

```text
Phase A — resyncing 3 stale sidecars
  ✓ ADR-NNN-api-versioning           (12.4s)
  ✓ ADR-NNN-caching-strategy     (18.1s)
  ⏳ ADR-NNN-rate-limiting… [▓▓▓░░░] ETA 22s
```

If any sidecar fails, Phase B does not run. Compile prints the aggregated failure summary and exits 1.

**Latency:** no SLO. Per-artifact resync is 30–60s p50.

### Phase B — Merge (always)

Reads every `<artifact>.edikt.yaml` under the configured decisions directory, the configured invariants directory, and the configured guidelines directory. Validates against `templates/schemas/gov-sidecar.v3.schema.json`. Groups by topic. Renders the four `compile_schema_version: 3` output surfaces from the merged directive set with canonical serialization — the ambient core, per-topic files, `delivery-map.yaml`, and `manifest.yaml` (see [Output structure](#output-structure) below).

Pure deterministic merge — no LLM, no `Task`/`Agent` dispatch, no shell-out. A static-analysis test (`tools/edikt/check/no-llm-in-merge.sh`) verifies that no LLM-dispatch symbol is reachable from the Phase B code path. The check runs in CI.

**Latency budget:**

| Mode | Budget |
|---|---|
| Full regenerate from cold cache (50 sidecars) | `<5s` |
| No-op (all sidecars unchanged) | `<500ms` |
| `--check` mode | `<2s` |

**Diff-only rendering:** topic files carry a `_fingerprint:` field — a sorted SHA-256 of contributing sidecar paths and content hashes. If a fingerprint matches the existing file's, Phase B skips the rewrite. Modifying one sidecar therefore only rerenders its topic file.

#### The `_fingerprint:` field — stability contract

The `_fingerprint:` line in the YAML frontmatter of every `.claude/rules/governance/<topic>.md` is the short-circuit that gives Phase B its `<500ms` no-op budget. It is a sorted SHA-256 over the contributing sidecar paths and their canonical-marshaled content. Treat it as opaque, tool-owned bytes:

- **Do not hand-edit or strip the line.** Doing so forces a full re-render of that topic file on the next compile (correctness preserved; performance degraded for one run).
- **The field lives in the compiled topic file, not in the sidecar schema.** Sidecars carry source-of-truth content; the fingerprint is a derivation observable on the output side, which is where the determinism guarantee binds.
- **The hash is canonicalized over the marshaled sidecar bytes.** Re-running compile with byte-equal input produces a byte-equal fingerprint.
- **Why it's not in the sidecar:** the sidecar is human-reviewable structured data; embedding a hash of the rendered output in the input would couple the input and output layers. Compile can update sidecars for source resync or identity repair.

If you see fingerprints differing across runs with no apparent input change, file an issue — that's a determinism break, which is a bug.

### Phase C — Verify gate (always, post-merge)

After Phase B succeeds, `gov compile` shells to `bin/edikt verify all` as a subprocess. The walker runs every `verify:` shell command declared in every gov / prd / spec sidecar under the configured artifact dirs.

```text
Phase B done: 3 topic files rendered
  + gov/ADR-NNN — 4 passed, 0 failed, 0 skipped
  + gov/ADR-NNN — 2 passed, 0 failed, 1 skipped
  + gov/INV-NNN — 8 passed, 0 failed, 1 skipped

summary: 39 sidecars (0 failing); 168 items: 14 passed, 0 failed, 0 timeout, 154 skipped
```

If any verify failed or timed out, `gov compile` says so and carries on:

```text
note: post-compile directive verify exited 1 — reported only; the compile is not failed by it. Phase-end review verifies.
```

**This is reported, not enforced, and that is a deliberate demotion.** A directive's `verify:` is a shell command guessed from prose by an extractor and then run without judgement, which was never a fit gate for whether a compile is good; the phase-end reviewer is the one verification surface. The compile's exit code now answers only whether the render succeeded. If you were gating CI on `gov compile` catching a failing directive verify, gate on `bin/edikt verify` instead.

The post-merge verify is **skipped** in three cases:

- `--check` mode — nothing was written, so there's nothing to verify.
- `--json` mode — its text output would corrupt the structured payload. JSON consumers should run `edikt verify all --json` themselves if they need both.
- `--skip-verify` — explicit opt-out, recorded in compile output.

Items declared without a `verify:` field are recorded as `skipped:operational` so coverage can be measured separately from health. The doctor's "Sidecar Verify Coverage" line surfaces low coverage as a soft warning.

### `--check` mode

`--check` (and its alias `--dry-run`) **never writes** — not a sidecar, not a rendered surface, not the trust store. It skips Phase A dispatch and Phase B. If any sidecar is stale it prints one `stale:` line per sidecar and exits 1:

```text
  stale: ADR-NNN — anchor drift, 2 anchor(s) mechanically repairable; not written (--check) — run edikt gov compile
  stale: ADR-NNN — directive[3].anchor[0]: quote not found at lines 52-53
error: 2 sidecar(s) stale — 1 mechanically repairable (run edikt gov compile), 1 need extraction (run /edikt:gov:compile in Claude Code)
```

Anchor drift that the deterministic autorepair can resolve still counts as stale. `--check` measures the repair on a copy and reports it; `edikt gov compile` applies it, keeping the sidecar's `$schema` header and copying only the matched span of the prose into the quote. A partially repairable sidecar is listed once, naming the anchor that is still stale after the repair. When nothing is stale, the verdict line carries the computed count: `edikt gov compile --check: anchor drift: 0 stale (N sidecar(s))`.

`--trust` records the project in your user trust store, which is a write, so `--check --trust` and `--dry-run --trust` are refused with exit 2.

CI gates run `--check`. Because `--check` never dispatches a subagent and never writes, it is deterministic and fast.

### Per-record source review

Alongside the body-drift summary, compile prints one actionable line per active
record needing review, combining its reasons:

```text
<record-id> — body-drift, rule-source-missing — run /edikt:<kind>:compile <record-path>
```

Reasons can include `body-drift`, `rule-source-missing`, and
`unmeasured-shifted` (no body baseline and a shifted quote). Read the source before
running the indicated per-artifact compile. Body drift is advisory. Carried rules
and quotes found twice or more produce a `rule-source-missing` warning; the warning
alone does not make `--check` red. A non-carried quote found nowhere is stale and
makes `--check` exit 1. Matching uses whitespace-normalised quotes, not old line
positions alone.

### Duplicate rule ids

`rule-id-duplicate <rule-id>` means two entries in a sidecar share an identity.
`--check` reports the collision and exits 1 without writing. A normal
`edikt gov compile --skip-verify` repairs it deterministically: the first occurrence
in YAML file order keeps its id, later occurrences receive unused ids, and the
counters advance above every used value. Review each `renumbered <old-id> -> <new-id>`
line and the sidecar diff. `rule-id-counter-low` is also repaired; do not lower a
counter to reuse an old number.

### edikt gov check-rules

Usage: `edikt gov check-rules [project-root]`. This read-only, advisory report
compares schema-3 automatic rules with their source wording and groups findings
by record. It does not rewrite rules or approve their meaning.

| Class | What it reports |
|---|---|
| `no-modal-source` | Directives without modal source wording outside the invariant Statement or ADR Decision section; aggregated per record. |
| `polarity-flip` | Different negation counts in the rule and its quoted source. |
| `modal-strength` | Different modal strength in the rule and source. |
| `unsupported-qualifier` | An absolute qualifier such as “No exceptions.” without sufficient source support, or despite an exception. |
| `dropped-marker` | A source scope marker such as “every”, “only”, “unless”, or “except” missing from the rule. |
| `uncovered-modal-line` | A modal source sentence without a covering rule anchor in the scanned normative sections (or guideline body). |

The final count line is `checked N rules in M records: F findings`. The rule
count includes directives, prohibitions, and manual rules; manual rules contribute
to the count but are not compared with source anchors. Multiple findings can name
one automatic rule. Records that cannot be checked are named explicitly.
Exit 0 means the report ran, even with findings; exit 2 means no readable v3 corpus
was available or the corpus could not be read. Review findings against the prose;
zero findings is not an approval of the rules.

### Concurrent compile

Compile takes an advisory file-lock at `.edikt/state/compile.lock`. A second invocation while one is running waits by default, or fails fast with `--no-wait`.

### `--json` (two-phase mode)

`gov compile --json` emits a single JSON document on stdout summarizing both phases. Prose progress lines are routed to stderr at low verbosity so machine-readable consumers see only the JSON object.

Shape:

```json
{
  "status": "ok",
  "phase_a": {
    "dispatched": 0,
    "stale": 0,
    "stale_ids": [],
    "bootstrap": 0,
    "repairable": 0,
    "repairable_ids": [],
    "errors": []
  },
  "phase_b": {
    "topics_rendered": [],
    "topics_unchanged": ["governance/architecture.md", "governance/compile.md"],
    "index_written": false,
    "total_directives": 138
  }
}
```

`status` is `"ok"` on a successful run, `"error"` when compile exited non-zero (the run still completed enough to emit JSON; check `error` for the message). Phase A's `dispatched` and `stale` counts agree on a successful resync (every stale sidecar was dispatched). Under `--check`, `repairable` / `repairable_ids` name the subset of `stale_ids` whose anchor drift `edikt gov compile` repairs without an extraction; `repairable_ids` is always an array, `[]` when there are none. On Phase A failure, `phase_a.errors[]` lists each artifact that failed and `phase_b` is omitted (Phase B does not run when Phase A failed). Output shape is the contract — exit codes carry status; output is for machine-to-machine piping or human consumption.

`--dry-run` is an alias for `--check` (added for parity with `migrate sidecars` and `verify` flag conventions).

## How it works

### Sidecar reads (v0.6.0+)

Each governance document (ADR, invariant, guideline) has a co-located `<artifact>.edikt.yaml` sidecar that holds its compiled directives. Rule content comes from sidecars; compile also reads the prose to locate source quotes and measure drift. For example:

```yaml
schema_version: 3
next_rule_seq: 2
next_manual_seq: 1
topic: cache
path: redis-cache.md
signals: [cache, redis, ttl]
directives:
  - id: GL-redis-cache.R1
    text: "All Redis instances MUST use allkeys-lru eviction."
    source_excerpts:
      - line_start: 42
        line_end: 42
        quote: "All Redis instances MUST use allkeys-lru eviction."
```

Sidecar shape and lifecycle are documented under [Sidecar Architecture](/governance/sidecar). The per-artifact `:compile` commands and the `/edikt:gov:compile` Phase A regenerator both invoke the same locked `sidecar-extractor` agent in a forked subagent context — there is no cross-artifact bleed.

### Refusal on legacy in-body sentinels

If a project still has legacy in-body `[edikt:directives:start]` blocks, compile refuses and exits non-zero. The remedy is [`/edikt:migrate`](/commands/migrate), which lifts the blocks, verifies nothing was dropped and recompiles. Both the slash command's one-line error and the binary's refusal name `/edikt:migrate`; the binary also names, for headless use, `edikt migrate lift --dry-run` followed by `--apply`. `/edikt:upgrade` only detects the blocks and points to `/edikt:migrate`. There is no double-parser window — compile reads sidecars only.

### Topic grouping

Directives from all sources are grouped by topic. All caching rules from different ADRs and guidelines merge into `governance/cache.md`. All database rules merge into `governance/database.md`. Each directive keeps its source reference.

### Two loading mechanisms

1. **`paths:` frontmatter** — Claude Code auto-loads a topic file when editing a matching file. Platform-enforced, no reasoning step.
2. **Skill-package selection** — a topic whose contributing sidecars declare no globs has no rules file to load, so it ships as `.claude/skills/edikt-<topic>/SKILL.md` and is selected by the task's language, before anything has been touched.

Through v0.8.x there was a third: `bin/edikt hook match` read `directive-index.yaml` and matched the file being written against each directive's own glob, firing a PreToolUse refusal for `must` or PostToolUse `additionalContext` for `advisory`. That channel is retired. `delivery-map.yaml` keeps the routing record it needed — which directive governs which path, at which grade, through which surface — and nothing is injected as an edit lands.

There is no keyword-matched routing table in the current output (`compile_schema_version: 3`) — that mechanism was retired. See [How Governance Compiles](/governance/compile) for the full history.

## Output structure

Phase B renders four surfaces under `.claude/rules/`, per `compile_schema_version: 3`:

```text
.claude/rules/
├── governance.md                        ← ambient core: pathless invariants + one-line topic index (always loaded)
└── governance/
    ├── architecture.md                  ← topic file: pathless/manual content for topic "architecture"
    ├── cache.md                         ← topic file: pathless/manual content for topic "cache"
    ├── delivery-map.yaml                ← glob-keyed routing record; carries no directive text
    └── manifest.yaml                    ← every surface's path + kind + SHA-256, no timestamp
```

A topic file carries every directive of its topic, so an empty `Directives`/`Prohibitions` region means a topic with no directives rather than one whose directives were routed elsewhere. A topic with no `paths:`-declaring or pathless sidecars at all renders no topic file and is reached only through its skill package (`.claude/skills/edikt-<topic>/SKILL.md`).

### Governance index (governance.md)

The ambient core. Contains only:

- Pathless-invariant canonical statements — the rules that hold everywhere, no exceptions, regardless of the file touched
- The Retired Register
- A one-line topic index (short task-language description per topic, no keywords)

The **Retired Register** sits after **Non-Negotiable Constraints** in the
always-loaded core. It points from superseded records to their recorded successors
and carries unsuppressed, unscoped rejected-alternative prohibitions from accepted
ADRs. Superseded records without a successor are reported for repair instead of
receiving an incomplete pointer. This
keeps retired choices visible before work begins without restoring their old
active directives. It is generated from record lifecycle metadata and prohibitions;
change the source through its lifecycle process and recompile rather than editing
the register by hand.

No routing table, no aggregate reminders, no verification checklist — those were retired with schema 2. See [How Governance Compiles](/governance/compile) for the full four-surface breakdown.

### Topic files (governance/*.md)

Each contains:
- `paths:` frontmatter for auto-loading — the union of every contributing sidecar's declared globs
- A `Directives`/`Prohibitions` region carrying every directive of the topic, `paths:`-scoped or not (empty only when the topic has none)
- A hand-authored `ManualDirectives` region (may also be empty)
- A `Reminders` section only when a reminder adds to a rule; verification items stay in sidecars

### Delivery map (delivery-map.yaml) and manifest (manifest.yaml)

`delivery-map.yaml` is the machine-readable routing record, not a delivery surface: glob-keyed, naming under each glob the `id`, pinned `grade`, `class`, `topic` and delivering `surface` of every directive that governs that path, and deliberately carrying no directive text. It is the one source of path→directive scope — read by `bin/edikt hook match`, `edikt gov scope`, the session tally and the prune counter — and nothing loads it into a model's context. `manifest.yaml` lists every rendered surface with its SHA-256, deliberately with no timestamp, so it's byte-identical across byte-identical input and can tell a stale render from a fresh one.

## Compilation summary

```text
✅ Governance compiled

  governance/cache.md
    ← ADR-NNN (§Eviction, §TTL Strategy)
    ← guideline-database.md (§Caching)

  governance/database.md
    ← ADR-NNN (§Queries, §Migrations)

  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  5 ADRs + 2 invariants + 1 guideline
  → 3 topic files + index
  → 27 total directives
  Sidecar coverage: 8/8 documents (100%)
```

## Contradiction detection

Before writing, the command checks for contradictions — this runs unconditionally; it isn't a config toggle:

```text
⚠️  Contradiction detected:
    ADR-NNN: "Claude Code only — no multi-tool support"
    ADR-NNN: "Support Cursor for rule distribution"

    Resolve before compiling. Supersede one or reconcile both.
```

Three kinds of conflict, three different severities:

- **ADR-vs-ADR** — direct contradictions ("use X" vs "never use X"), scope conflicts, approach conflicts. Reported, and compile pauses to ask whether to proceed anyway or abort (outside `--check` mode, which reports and stops without writing).
- **Guideline vs invariant** — always an error. Invariants are non-negotiable, so the guideline loses.
- **Guideline vs ADR** — a warning, not a hard stop.

Also checked in the same pass: superseded ADRs still referenced by an active spec or plan.

## Cross-reference validation

Every directive that references an ADR or invariant (`ref: ADR-NNN`, `ref: INV-NNN`) is verified against the actual source file. If the referenced identifier doesn't exist in the source document, compile names the rule, the reference and the `:compile` command that extracts the document again, and asks whether to proceed anyway or abort.

This also runs in `/edikt:gov:review` when scoring sidecars.

## CI validation

```bash
/edikt:gov:compile --check
```

Reports contradictions, conflicts, sidecar staleness, and directive counts without writing any files. Exits 1 if any sidecar is stale, including drift autorepair could fix (run `edikt gov compile` to apply a mechanical repair, `/edikt:gov:compile` without flags to re-extract).

## Orphan ADR detection

Compile detects ADRs with no directives and no `no-directives:` reason field.

**Warn-then-block semantics:**

1. First compile with an orphan ADR — warns with the ADR path and exits 0 (non-blocking).
2. Second consecutive compile with the same orphan (or a superset) — blocks with exit ≠ 0.

Resolve by:
- Regenerating the ADR's sidecar with directives (`/edikt:adr:compile`)
- Or marking the ADR with `no-directives: <reason ≥ 10 chars>` in its frontmatter (for ADRs that are deliberately non-directive, e.g., purely contextual records)

**State persistence:**

Orphan state is tracked in `.edikt/state/compile-history.json` via atomic rename. The `.edikt/state/` directory is auto-appended to `.gitignore` — this is local machine state, not repo state.

**`no-directives:` misuse warning (v0.7.3):** `no-directives:` only suppresses the orphan warning above — it has no effect on which directives compile. If an artefact carries the key but its directives list is actually non-empty, compile now warns that the key isn't doing what its name suggests, and points at `suppressed_directives` for actually removing directives from compilation. Non-blocking, same grace period as the other warnings on this page.

## Directive quality checks

Before writing, compile invokes the shared directive-quality sub-procedure (`commands/gov/_shared-directive-checks.md`) — the same sub-procedure used by `/edikt:gov:review`. It covers:

- Warns on multi-sentence directives without `canonical_phrases`
- Warns when a `canonical_phrase` value does not appear in the directive body
- **`no-directives` reason validation** — if `no-directives:` is present, the reason must be ≥ 10 characters and not a placeholder (`tbd`, `todo`, `fix later`)

These checks are warn-only. Hard-fail is targeted for a future release.

## `canonical_phrases` and `behavioral_signal` (legacy, currently inert)

These two fields existed on the pre-v0.6.0 in-body sentinel block. They are **not** part of the current `gov-sidecar.v2` schema (see the sidecar shape under [Sidecar reads](#sidecar-reads-v0-6-0) above — no such fields) and compile does not read or forward them. `/edikt:gov:benchmark`'s behavioral-signal filter currently has nothing to match against and short-circuits to "all skipped." See [Sentinel Blocks](/governance/sentinels) for the legacy field reference.

## Migration check (v0.6.0)

At start, compile detects pre-v0.6.0 in-body `[edikt:directives:start]` blocks. If any are found in non-skip-list, non-fenced files, compile refuses with:

```text
✗ Migration required. Run /edikt:migrate to lift each legacy block into a sidecar, verify, and recompile.
```

There is no fallback to in-body sentinel parsing. v0.6.0 reads sidecars only. See [Sidecar Migration](/guides/sidecar-migration) for the walkthrough.

## When to run

Run after:
- Capturing a new ADR with `/edikt:adr:new`
- Adding an invariant with `/edikt:invariant:new`
- Updating a guideline file
- Editing the prose body of an existing accepted ADR or active invariant (Phase A will auto-resync the sidecar)

## What's next

- [/edikt:gov:review](/commands/gov/review) — review directive quality and check for contradictions
- [/edikt:adr:new](/commands/adr/new) — capture an architecture decision
- [/edikt:invariant:new](/commands/invariant/new) — add a hard constraint
