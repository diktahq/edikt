# Sidecar Architecture

In v0.6.0, every governed artifact — every ADR, Invariant Record, and guideline — has a co-located sidecar that holds its compiled directives. edikt only ever writes to the sidecar. Your prose `.md` is never touched by `gov:compile`.

```text
api-design.md          ← you write the prose
api-design.edikt.yaml  ← edikt writes the rules
```

The YAML sidecar shares the artifact's base name and conforms to
`templates/schemas/gov-sidecar.v3.schema.json` (`schema_version: 3`). Schema 3
adds stable rule identities and per-record counters. Schema 2 introduced the
multi-anchor `source_excerpts[]` shape; migrate older shapes first, then use
[`migrate to-v3`](/commands/migrate#edikt-migrate-to-v3) to add identities.

## Why this exists

In the legacy format, every accepted ADR carried a generated `[edikt:directives:start]` block at the bottom of its prose body. Compile mutated the file in place under an `EDIKT_COMPILE_IN_PROGRESS` bypass. Accepted ADRs are immutable — but the boundary was definitional, not structural. Every reader had to know "the sentinel block is generated, the rest is not."

That contract broke twice in v0.6.0-rc1:

1. **Cross-artifact context contamination.** Compile ran across many ADRs in one Claude session. The parent context absorbed every ADR's prose; by the time it extracted a later ADR's directives, it had already deduplicated against earlier ones and silently dropped directives.
2. **Compile coupled to the parent session.** Because compile mutated immutable files, it had to run inside the session that set `EDIKT_COMPILE_IN_PROGRESS`. External tooling — a CI workflow, a separate terminal — couldn't participate cleanly.

The sidecar pattern makes the boundary structural. Two files, two writers: you own the `.md`, edikt owns the `.edikt.yaml`. Each artifact compiles in its own fresh subagent context with a locked extraction prompt — no cross-artifact bleed.

## What's in a sidecar

```yaml
schema_version: 3
next_rule_seq: 2
next_manual_seq: 2
topic: api
path: api-design.md
signals: [api]
directives:
  - id: GL-api-design.R1
    text: "Public API routes MUST be versioned."
    source_excerpts:
      - line_start: 8
        line_end: 8
        quote: "Public API routes MUST be versioned."
manual_directives:
  - id: GL-api-design.M1
    text: "API reviews MUST include compatibility checks."
```

| Field | What it is |
|---|---|
| `schema_version` | `3`; the sidecar schema version is separate from the rendered output's `compile_schema_version`. |
| `path` | Relative path to the parent `.md`; doctor verifies that it resolves to the sibling. |
| `topic` / `signals` | Topic slug for delivery grouping, and legacy domain keywords. |
| `directives[].id` / `prohibitions[].id` | Stable `<record-id>.R<n>` identity. Both lists share one sequence. |
| `manual_directives[]` | Objects with `id: <record-id>.M<n>` and `text`, using a separate sequence. |
| `next_rule_seq` / `next_manual_seq` | Next unused positive integers, strictly above every corresponding number already used. Never lower them or recycle an identity. |
| `directives[].text` | The rule delivered to the model. |
| `source_excerpts[]` | One or more source quotes with line ranges; the binary locates the quotes in the prose. |
| `carried` | Optional boolean on an automatic directive or prohibition: an old rule retained when extraction could not match its source uniquely. |
| `actor_scope` | Optional metadata identifying an edikt operation as the subject; retained across extraction. |
| `verify` | Optional mechanical check on directives, prohibitions, or structured verification items. Omit it when no check is available. |

Numbered records use their record id as the prefix. Slug-named guidelines use
`GL-<slug>`: `api-design.md` produces `GL-api-design.R1`, with manual rules such
as `GL-api-design.M1`.

### Rules kept across extractions

The binary assigns identities; the extractor supplies source quotes, not ids.
A sentence is a rule if it has modal wording or sits in an invariant's
**Statement** or an ADR's **Decision** section. Elsewhere, sentences without
modal wording are context and do not receive rule ids.

Re-extraction matches rules by their located source quotes. A matching rule
keeps its identity and approvals. New rules consume the next counter value;
unmatched old rules remain with `carried: true` rather than disappearing.
Manual rules remain intact. Removing a source sentence does not silently delete
its rule: review the retained entry and record an explicit removal with a reason
when retirement is intended.

Quote lookup collapses runs of whitespace to one space, so wrapping or indentation
alone does not change identity. Punctuation and Markdown markers remain literal.
Generation and drift checks use the same whitespace-normalised lookup.

A quote found twice (or more) is ambiguous. An unresolved carried rule or an
ambiguous quote produces a `rule-source-missing` warning, not an automatic
re-extraction loop. Read the source and use a longer unique quote, then run the
record's per-artifact compile. A non-carried quote found nowhere is **stale** and
makes `gov compile --check` exit 1; the carried-rule warning alone does not.

Forbidden legacy hash fields: `source_hash`, `directives_hash`, `agent_prompt_version` — all forbidden at the root. `body_digest` is a separate committed baseline for advisory body drift, not a replacement for source-quote checks.

### `verify:` and the completion-evidence discipline

Every claim-bearing slot in a sidecar — `directives[]`, `prohibitions[]`, structured `verification[]` on gov; `requirements[]` and `acceptance_criteria[]` on PRD and SPEC — MAY carry an optional `verify:` field. The runner (`bin/edikt verify gov|prd|spec <ID>`) executes each one via `bash -c` with a 30-second timeout. Exit 0 is a pass, non-zero is a fail, and missing means "skipped".

The discipline is wired into every completion-claiming path: `/edikt:sdlc:prd ship` refuses on failure, and drift folds failures into its report. `gov compile` runs the post-merge verify and prints its result but does not fail on it — its exit code answers only whether the render succeeded, since the phase-end reviewer is the one verification surface. The doctor's "Sidecar Verify Coverage" line surfaces gaps as soft warnings — never blocks. See [`edikt verify`](/commands/verify) for the full contract.

## When sidecars regenerate

| Trigger | Command | Scope |
|---|---|---|
| New artifact | `/edikt:adr:new`, `/edikt:invariant:new`, `/edikt:guideline:new` | Creates the `(.md, .edikt.yaml)` pair atomically via a forked subagent with a locked extraction prompt. |
| Manual refresh | `/edikt:adr:compile <id>`, `/edikt:invariant:compile <id>`, `/edikt:guideline:compile <id>` | Regenerates exactly one sidecar. Idempotent — running twice on an unchanged body produces a byte-equal sidecar. |
| Compile auto-resync | `/edikt:gov:compile` Phase A | Detects stale sidecars (unresolved non-carried source quotes) and dispatches per-artifact `:compile` commands in parallel (concurrency 8). |

The dispatcher is always the same: the `sidecar-extractor` agent runs in a forked subagent with a single artifact path, a locked prompt, `Read + Write` tools, and `maxTurns: 1`. The locking prevents prompt drift; the forking prevents cross-artifact contamination.

## Two-phase compile

`/edikt:gov:compile` runs in two phases:

**Phase A — Resync (conditional).** If any sidecars are stale, dispatch parallel subagents to regenerate them. Concurrency 8, continue-on-error, mandatory progress UI on stderr. No latency SLO — resync legitimately costs LLM time.

**Phase B — Merge (always).** Read every sidecar, group by topic, render `.claude/rules/governance/<topic>.md`. Pure deterministic merge. No LLM, no `Task`/`Agent` dispatch. Latency: `<5s` cold, `<500ms` no-op, `<2s` for `--check`. A static-analysis test enforces that no LLM-dispatch symbol is reachable from the merge code path.

`--check` mode skips Phase A entirely. If any sidecar is stale, `--check` exits 1 with the list of stale sidecars and a single recovery command. CI gates run `--check`.

The full latency story is on the [Compile](compile) page.

## Topic files

Phase B writes one file per topic under `.claude/rules/governance/`, plus two machine-readable surfaces alongside them:

```text
.claude/rules/governance/
├── architecture.md            ← topic file: pathless/manual directives with topic: architecture
├── hooks.md                   ← topic file: pathless/manual directives with topic: hooks
├── release.md
├── tooling.md
├── delivery-map.yaml          ← glob-keyed routing record: which directive governs which path, and which surface delivers it
└── manifest.yaml              ← every rendered surface, path + kind + SHA-256, no timestamp
```

Not every topic renders a topic file: a topic whose contributing sidecars declare no `paths:` at all is reachable only through its skill package (`.claude/skills/edikt-<topic>/SKILL.md`) instead.

A sidecar's `Directives`/`Prohibitions` text contributes to its topic file's compiled-directives region whether or not that sidecar declares `paths:` — the topic file carries every directive of its topic, so an empty region between the open and close sentinel markers means a topic with no directives at all.

That is the opposite of what v0.8.x did. Under the old single-home rule a `paths:`-declaring sidecar sent its directive text to `directive-index.yaml` alone, to be delivered as a matching edit landed, and a thoroughly-scoped corpus therefore rendered topic files whose compiled-directives regions were empty by design. That surface is retired and its entries were re-homed into the topic files; `delivery-map.yaml` kept the routing record, without the directive text.

Each topic file carries a `_fingerprint:` field in its frontmatter — a sorted SHA-256 of the contributing sidecar paths and content hashes. If a single sidecar changes, only its topic file rerenders; every other topic file is byte-equal across the two compiles. This keeps `git diff` legible after edits. `manifest.yaml` gives the same freshness guarantee across the whole render: it lists every surface's SHA-256 with no timestamp field, so it is byte-identical for byte-identical input.

## Editing rules manually

Add hand-authored obligations to `manual_directives` as `id`/`text` objects,
using the next `.M<n>` identity and advancing `next_manual_seq`. Their text must
use binding modal wording such as MUST, MUST NOT, REQUIRED, SHALL, or SHALL NOT.
Re-extraction preserves these entries.

Review generated rules against their source before changing them. Re-extraction
preserves old rules, so deleting prose is not a removal mechanism. Use an explicit
removal carrying a reason when a rule should retire. Accepted ADR prose remains
immutable; use its lifecycle process rather than rewriting the accepted decision.

## Doctor checks

`/edikt:doctor` runs sidecar-health checks:

| Check | Severity |
|---|---|
| `ORPHAN` — `.edikt.yaml` with no sibling `.md` | Hard fail |
| `MISSING` — `.md` with no sibling `.edikt.yaml` | Hard fail |
| `PATH MISMATCH` — sidecar's `path:` doesn't resolve to the sibling | Hard fail |
| Schema validation failure | Hard fail |
| `rule-id-duplicate` / `rule-id-counter-low` | Hard fail; run `gov compile --skip-verify` to repair identities and counters |
| `rule-source-missing` — carried rule or quote found more than once | Warning; review the source and re-extract the record |
| `directives: []` — empty sidecar (deliberately or after edit) | Soft warning |

The empty-directives warning prompts a source review; retained carried rules remain visible even after a prose rewrite.

## Migration from legacy in-body blocks

v0.6.0 reads sidecars only — there is no fallback to in-body sentinels. The first time you upgrade a project, `/edikt:upgrade` detects legacy `[edikt:directives:start]` blocks and points to `/edikt:migrate`, which runs `edikt migrate lift` (`migrate sidecars` is a deprecated alias). The migration:

- Lifts existing sentinel blocks into co-located sidecars
- Detects schema version per-artifact (v0.4.3 `content_hash:` legacy vs v0.5.x/v0.6.0-rc1 `source_hash:`)
- Removes the in-body block from each `.md` only after the sidecar writes successfully
- Walks only the decisions, invariants and guidelines directories; skips `README.md` and `TEMPLATE.md`, superseded or deprecated records, files that opt out (`migration: skip`, `documents_legacy_format: true` or `sidecar: skip` in frontmatter, or a `<!-- edikt:migration:skip -->` / `<!-- edikt:sidecar:skip -->` comment), and any sentinel block that lives inside a fenced code region (see [Skip list and fence detection](/commands/migrate#skip-list-and-fence-detection))

Until `/edikt:migrate` has run, `/edikt:gov:compile` refuses with a single-line actionable error. `/edikt:upgrade` does not lift the blocks: it detects them and points to `/edikt:migrate`. There is no double-parser window.

The full walkthrough is in [Sidecar Migration](/guides/sidecar-migration).

## Reference

- Schema: `templates/schemas/gov-sidecar.v3.schema.json`
