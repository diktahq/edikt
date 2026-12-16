---
title: "What is edikt? — Governance Layer for Agentic Engineering"
description: "edikt governs your architecture and compiles your engineering decisions into automatic enforcement. It governs the Agentic SDLC from requirements to verification."
---

# What is edikt?

**The governance layer for agentic engineering.**

AI coding agents have memory. They don't have governance. That memory is local — never shared, never reviewed, never consistent across a team. Architectural decisions made last month live in Slack threads or nowhere. Standards exist in a memory file (`CLAUDE.md`, on Claude Code — one of edikt's supported harnesses) that drifts the moment someone forgets to update it.

The result: every engineer's agent works differently. Same team, same codebase, different output. Decisions contradicted. Patterns ignored. Technical debt generated at machine speed.

edikt governs your architecture and compiles your engineering decisions into automatic enforcement. It governs the Agentic SDLC from requirements to verification. It doesn't tell you what to build. It ensures that what you decided to build is what actually gets built.

The lifecycle examples below describe the Claude Code integration. [Codex support](#codex-support) delivers governance instructions, optional hooks for visibility and managed-region protection, and review by instruction; its hooks do not check rule compliance.

## The problem

You've told your agent your patterns. You've explained your architecture. You've corrected the same mistakes ten times. And then a new session starts, and you do it all over again.

This isn't a model problem. It's a governance problem. Models are stateless by default. Without enforcement, every session starts from zero.

<Terminal title="Claude Code — without edikt">
<T in>build the payment handler</T>
<T>func HandlePayment(w http.ResponseWriter, r *http.Request) {</T>
<T>    db.Query("INSERT INTO payments...")  // business logic in handler</T>
<T>    panic("stripe not configured")       // told you a hundred times</T>
<T>}</T>
<T in>I said — no DB calls in handlers, return errors don't panic, use the service layer. We have an ADR for this.</T>
<T>"You're right, let me fix that..."</T>
<T dim>// Tomorrow. New session. Same mistakes.</T>
</Terminal>

Not because the model is incapable. Because there's no governance — no enforcement, no persistent decisions, no feedback loop.

And on a team, the problem multiplies. Five engineers, five different agent sessions, five different interpretations of "follow the coding standards." The output looks like it came from five different organizations. Code review becomes standards enforcement — catching what the model should have known, every PR, every day.

## The fix is structural, not conversational

You can't fix a stateless tool by talking to it more. You fix it by installing governance.

```bash
/edikt:init
```

Describe your project once, in plain language. edikt infers the architecture from that description, reads what's already in the repo, picks the rules that match, and generates everything — you confirm and adjust. It doesn't interrogate you. The alternative is twenty yes/no questions in a configuration wizard, and a wizard produces a worse result for a structural reason: it can only ask what its authors anticipated, and you answer from memory, out of context, about a codebase the wizard never looked at. One good description beats a questionnaire.

edikt installs your standards where the model reads them automatically — before writing a single line of code.

<Terminal title="Claude Code — with edikt">
<T in>build the payment handler</T>
<T dim>// Thin handler — delegates to PaymentService</T>
<T dim>// Returns error — no panics</T>
<T dim>// No DB calls — service layer handles persistence</T>
<T dim>// Named constants — no magic strings</T>
<T dim>// Because it read .claude/rules/go.md, architecture.md,</T>
<T dim>// error-handling.md before touching your code</T>
</Terminal>

The reminders disappear. The standards stick.

A CLAUDE.md is a suggestion the model reads once. `.claude/rules/` is enforcement it follows on every file, every session — without being reminded.

Ready to try it? [Get Started — 5 minutes](/getting-started)

## Two systems, one goal

edikt delivers governance through two systems that reinforce each other.

**Architecture governance & compliance** captures your architecture decisions, detects new ones mid-session, and compiles everything into enforcement the model reads automatically — architecture choices, constraints, conventions, and correctness standards.

**Agentic SDLC governance** governs the full lifecycle from requirements to verification — PRD, spec, artifacts, plan, execute, drift detection — with specialist review at every critical step.

The two systems connect: the lifecycle surfaces new engineering decisions. Compiled decisions constrain the lifecycle. Decisions compound rather than decay.

## The Agentic SDLC

Without edikt, the engineering cycle is scattered — requirements in Notion, decisions in Slack, specs in someone's head, and no way to verify the implementation matches any of them.

edikt governs the full Agentic SDLC. You drive it through natural language, and each step references the one before it:

```text
PRD → spec → artifacts → plan → execute → drift detection
```

Each step feeds the next. Each must be accepted before the next begins. [What changes day-to-day](#what-changes-day-to-day) walks the sequence with the prompts and the output.

**Command references:** `/edikt:sdlc:prd`, `/edikt:sdlc:spec`, `/edikt:sdlc:artifacts`, `/edikt:sdlc:plan`, `/edikt:sdlc:drift`

## The governance loop

While the two systems handle what gets decided and what gets built, the governance loop handles enforcement throughout each session. While the model works, edikt governs — automatically, every session:

- The model writes a file → auto-formatted via PostToolUse hook
- The model makes a decision → signal detected, ADR capture suggested → compile updates directives
- Context compaction hits → plan phase and invariants re-injected automatically
- Plan phase starts → specialist agents review before the first line is written
- Security gate fires → critical finding blocks progression until resolved
- Feature shipped → drift detection verifies it matches the spec and ADRs
- New engineer joins → same standards, same agents, same decisions, day one

These aren't prompts. They're platform primitives — lifecycle hooks that fire automatically, path-conditional rules that gate on file type, and quality gates that block progression. edikt uses the harness's enforcement surface, not its conversation surface. This lifecycle description applies to Claude Code; Codex has the narrower coverage described below.

## What edikt installs

### Compiled governance directives

Tell it to compile your governance directives after capturing decisions:

> "Compile governance"

edikt reads your accepted ADRs, active invariants, and team guidelines and produces four things under `.claude/rules/`: an always-on ambient core loaded every session, per-topic files that load when you touch matching code, a machine-readable `delivery-map.yaml` recording which directive governs which path and which surface delivers it, and a manifest that proves nothing drifted. The ADRs are the source of truth. The compiled output is the enforcement format — see [Compile](/governance/compile) for the full render model.

```text
ADRs (accepted) + Invariants (active) + Guidelines
        ↓ /edikt:gov:compile
.claude/rules/ — ambient core, topic files, delivery-map.yaml, manifest.yaml
```

Update an ADR, recompile. One source of truth, one compile pass.

**Command reference:** `/edikt:gov:compile`

### Governance benchmark — `/edikt:gov:benchmark`

Compiled directives tell the model what to do. The benchmark tests whether they hold under adversarial prompts.

> "Run the governance benchmark"

edikt runs attack prompts against every directive with a `behavioral_signal` block — the machine-testable predicate that defines what a violation looks like. Each directive gets PASS, FAIL, or SKIP (no `behavioral_signal` populated).

**Currently inert under the v0.6.0+ sidecar architecture:** `behavioral_signal` was a pre-v0.6.0 in-body-sentinel field and isn't part of the current sidecar schema, so every directive reports SKIP until a schema extension restores it. See [`/edikt:gov:benchmark`](/commands/gov/benchmark) for the current status.

The benchmark is an opt-in tool — install separately:

```bash
./bin/edikt install benchmark
```

**Command reference:** `/edikt:gov:benchmark`

### Correctness guardrails — `.claude/rules/`

One `.md` file per standard. Path-conditional — each rule only fires on the files it's relevant to.

```text
.claude/rules/code-quality.md       ← every file
.claude/rules/testing.md            ← every file
.claude/rules/security.md           ← every file
.claude/rules/error-handling.md     ← every file
.claude/rules/go.md                 ← **/*.go only
.claude/rules/chi.md                ← **/*.go only
```

What gets enforced without being told:
- No `panic` — return errors with context
- No business logic in HTTP handlers
- No raw SQL string concatenation — parameterized queries only
- No `any` in TypeScript — typed all the way down
- Test behavior, not implementation

Base rules (code-quality, testing, security, error-handling) apply to every language. Language and framework rules layer on top — Go, TypeScript, Python, React, Next.js, Chi, and more. edikt detects your stack and picks the right combination.

Compiled governance and rule packs share the same enforcement surface — `.claude/rules/`. Together they define everything the model must follow.

They also sit upstream of your linter. The best engineering teams don't fix linting violations — they never write them in the first place. Not because they suppress warnings, but because the standard is understood before the code exists. That distinction is the whole argument: a linter is a detector. It runs after the fact, reports what is already wrong, and charges a correction round every time it fires — the model writes, the linter complains, the model rewrites. Rules move the standard to the other side of the keystroke. The model reads them before it writes, so the code arrives already conforming. The linter stays as a safety net and rarely fires. The goal isn't fewer lint errors. The goal is not writing lint errors.

### Lifecycle hooks

Claude Code hooks run at specific points during the session. These are the events you’ll see most often.

| Hook | What it does |
|------|-------------|
| SessionStart | Surfaces what changed since last session, relevant agents |
| PreToolUse | Refuses an edit that would change an edikt-managed region; warns if `docs/project-context.md` is missing |
| PostToolUse | Auto-formats code after every edit |
| Stop | Detects uncaptured decisions; suggests (never requires) an ADR for product architecture choices |
| SessionStart (after compaction) | Re-injects the active plan phase and invariants |
| UserPromptSubmit | Injects active plan phase on every prompt |
| SubagentStop | Logs agent activity and enforces quality gates |
| InstructionsLoaded | Logs which rule packs are active this session |

### Specialist agents — `.claude/agents/`

18 domain agents matched to your stack. Each applies a specific domain lens.

```text
architect  ← system design, ADRs, bounded contexts
security   ← OWASP, threat modeling, auth patterns
dba        ← schema design, migration safety, N+1 queries
api        ← API contracts, versioning, breaking changes
qa         ← testing strategy, coverage, flaky tests
```

Used in plan pre-flight review, review, and audit — or called directly.

### Project memory — `docs/`

The model knows your project identity, not just your file structure.

```text
docs/project-context.md        ← what the project is, stack, non-negotiables
docs/architecture/decisions/   ← why you chose your database, why you went with this architecture style
docs/architecture/invariants/  ← constraints that must NEVER be violated
```

Loaded automatically at session start via git-aware hooks.

## What changes day-to-day

**Defining requirements:**

> "Write a PRD for Stripe webhook delivery with retry logic and idempotency"

Structured requirements with acceptance criteria, generated from your description and project context. Lives in `docs/product/prds/` — referenced by everything that follows.

**Writing the spec:**

> "Write a spec for PRD-NNN"

edikt routes to `architect`, scans your codebase, and reads your existing ADRs before generating a technical specification from the accepted PRD — architecture decisions, trade-offs, alternatives considered.

**Planning execution:**

> "Create a plan for SPEC-NNN"

Phased execution with specialist pre-flight review:

<Terminal title="Pre-flight review">
<T>PRE-FLIGHT REVIEW</T>
<T>DBA</T>
<T err>  CRITICAL  Migration has no rollback — add DOWN migration before executing</T>
<T warn>  WARNING   No index on webhooks.status — queried in retry loop</T>
<T>API</T>
<T ok>  PASS      Endpoint contract looks stable</T>
</Terminal>

Fix the migration gap now. Takes 5 minutes. Would have taken an hour after.

**Quality gates:**

These fire automatically — you don't trigger them. When a specialist agent detects a critical finding during execution, the model presents the gate:

<Terminal title="Quality gate">
<T err>GATE: security — critical finding</T>
<T>   Hardcoded JWT secret in auth/handler.go:47</T>
<T>   This gate must be resolved before proceeding.</T>
<T>   Override this gate? (y/n)</T>
<T dim>   Note: override will be logged with your git identity.</T>
</Terminal>

**After implementation:**

> "Does the implementation match the spec?"

It compares what got built against the PRD acceptance criteria, spec requirements, artifact contracts, and ADR compliance.

<Terminal title="Drift report — SPEC-NNN">
<T>SUMMARY</T>
<T ok>  14 compliant (high confidence)</T>
<T hi>  2 likely compliant (medium)</T>
<T warn>  1 diverged</T>
<T>SPEC REQUIREMENTS</T>
<T warn>  Retry backoff — spec requires exponential with jitter</T>
<T dim>     expected: exponential backoff with jitter (ref: spec section 3.2)</T>
<T dim>     found: fixed 5-second retry interval</T>
<T hi>     action: Update RetryJob to use exponential backoff</T>
</Terminal>

**Governance dashboard:**

> "What's our status?"

<Terminal title="edikt status — my-project">
<T>GOVERNANCE HEALTH</T>
<T>  Rules:        4 active (code-quality, testing, security, go)</T>
<T>  Agents:       7 installed</T>
<T>  Decisions:    12 ADRs, 1 invariant</T>
<T>  Plan:         PLAN-NNN Phase 2/4 — in progress</T>
<T>CHAIN STATUS</T>
<T hi>  PRD-NNN accepted → SPEC-NNN accepted → artifacts accepted → PLAN-NNN in progress</T>
<T>GATE ACTIVITY</T>
<T ok>  security: 1 critical finding (resolved)</T>
<T ok>  dba: no findings</T>
</Terminal>

## For teams

Commit `.claude/` and `docs/` to your repo. Every engineer gets identical governance from the first session — no setup, no per-developer configuration.

What this means for code review: the standards violations stop arriving. When every engineer's agent follows the same rules, the same architecture decisions, and the same quality gates, code review shifts from catching formatting and pattern violations to evaluating design decisions. The baseline is handled.

What this means for onboarding: a new engineer opens the project, runs Claude Code (one of edikt's supported harnesses), and gets the same governance as the engineer who set it up six months ago. The standards, the decisions, the agents — all there. No tribal knowledge. No "ask Marcus how we do error handling here."

No drift between teammates. The junior engineer follows the architecture from day one.

On a team, a shared CLAUDE.md requires every engineer to read it, remember it, and follow it. edikt's rules fire automatically — no per-engineer discipline required.

[Set up edikt for your team — Getting Started](/getting-started)

## Across projects

If you run multiple projects — client work, internal products, microservices — edikt's governance installs per-project. Each project gets its own rules, its own decisions, its own agents matched to its stack.

The methodology stays constant: governance chain, quality gates, specialist review. The specifics vary: this project uses Go and PostgreSQL, that one uses TypeScript and MongoDB. Run `/edikt:init` on each.

When engineers rotate between projects, they don't start from scratch. The governance is already there. Same discipline, different codebase.

Maintenance is low by design. Rules update when you run the install script again. Decisions update when you compile. The overhead per project is a config file and the decisions you'd be making anyway — edikt just makes sure they persist.

[See how it works on your first project — Getting Started](/getting-started)

## Why Claude Code today

The full lifecycle uses Claude Code slash commands, specialist agents and phase evaluation. Teams using Codex can share the same decisions through the project instructions and skills below. The active harness controls model selection. An explicit override applies only where it is supported.

## Codex support

Add `codex` to `platforms` in `.edikt/config.yaml` while retaining `claude`:

```yaml
platforms: [claude, codex]
codex:
  hooks:
    enabled: false
  review:
    route: auto
```

Governance compile writes the root `AGENTS.md` managed block and `.agents/skills/`. Commit those generated instructions so teammates receive the same governance. Hooks are a separate project opt-in: `codex.hooks.enabled` defaults to `false`. Instructions and review remain available with hooks off.

### Opt in to hooks

During interactive setup in Claude Code (`/edikt:init`), edikt asks once per invocation when it detects a `.codex/` directory, an `AGENTS.md` file, or Codex on `PATH`. Only an explicit yes enables hooks. Other answers and non-interactive runs leave this setting unchanged; they do not revoke an existing team opt-in.

Use `edikt config` through `/edikt:config set codex.hooks.enabled true` or `/edikt:config set codex.hooks.enabled false` to change it later. The helper command is `edikt config codex-hooks set true` (or `false`). Then run `/edikt:gov:compile` to apply the setting. Compile generates `.codex/hooks.json` only when both `platforms` includes `codex` and the hook setting is `true`; disabling removes only edikt-owned hook configuration.

Codex presents two independent decisions: **folder trust** and **hook review** (the hook-trust prompt, “Hooks need review”), observed on Codex 0.166.0. edikt cannot grant either, and never writes Codex trust state. Review and answer those prompts in Codex. A changed hook definition can require hook review again; a separate clone needs both trust decisions again, observed on Codex 0.166.0.

### What the hooks cover

edikt registers only `SessionStart` and `PreToolUse` for Codex:

- `SessionStart` checks generated-file integrity, emits an `edikt: ` session line, and writes a heartbeat to the existing hook journal outside the repository. Its successful payload says `edikt: session hook ran (edikt vX.Y.Z, <nonce>)`; failures emit `edikt: DEGRADED (<reason>)`.
- `PreToolUse` protects edikt-managed regions and wholly generated surfaces, including `.codex/hooks.json`, against `apply_patch`/`Edit`/`Write` changes. After five denies in a session the guard becomes report-only and journals that state.
- Shell coverage is **detection only** through the integrity record outside the repository. Shell writes are not denied. Changes to protected generated files are reported at the next `SessionStart` or by `edikt doctor` as `DEGRADED (protected-file-changed)`.

These hooks provide visibility and managed-region protection only. They do not check every governance rule or run sidecar `verify` hints. There is no Codex Stop hook or Stop nudge. Hook faults can let a tool run, observed on Codex 0.166.0; opting in alone is not evidence of protection.

### A missing session line

The generated `AGENTS.md` instruction asks the agent to tell you when no line starting `edikt: ` is present: **edikt hooks may not be running**. A line is not proof of a healthy setup, and a missing line does not establish the cause. Acceptance and human visibility of the emitted `systemMessage` session line remain unmeasured; the earlier `additionalContext` channel reached the model without a visible TUI line, observed on Codex 0.166.0.

Run `edikt doctor` (or `/edikt:doctor`) in the checkout you are using. It is the authority for hook status:

| State | Meaning |
| --- | --- |
| `OFF` | The project hook opt-in is disabled. |
| `UNVERIFIED` | Other checks pass, but the live journal lacks successful evidence for both `SessionStart` and `PreToolUse` at the current hooks-file hash and edikt version. |
| `DEGRADED` | A check failed; doctor names the reason, such as missing trust entries, changed protected files, an unsafe binary path, or an unknown Codex version. |
| `ENFORCED` | Registration, integrity, binary path and install receipt, version pin, trust entries, verified Codex version, and current journal evidence all pass. This state covers managed-region protection only. |

**Current limit:** doctor reports the running Codex version as unknown because it has no authorised measured source for it. Enabled hooks therefore cannot currently reach `ENFORCED`; even with other checks passing, doctor reports `DEGRADED (codex-version-unknown)`. Trust entries alone and a printed session line do not replace journal evidence. Doctor also reports journal counts and the last typed failure.

For linked worktrees, hooks came from the main checkout only when the worktree also carried `.codex/hooks.json`, observed on Codex 0.166.0. Doctor names both checkouts and their delivery-map and integrity-record sources. Behaviour on other Codex versions remains unmeasured; do not assume it matches this observation.

### Review is an instruction

The `AGENTS.md` block and `edikt-review` skill instruct the agent to request a review when work is complete and before a pull request, in a fresh context. Give the reviewer only the prepared run directory, without the author's conversation summary or opinion of the change. A review that did not run is not a pass. Hooks never launch the reviewer.

`codex.review.route` accepts `auto` (default), `subagent`, or `launcher`:

| Route | Behaviour |
| --- | --- |
| `auto` | Selects the native sub-agent only with verified fresh-context evidence for the installed Codex version; otherwise selects the launcher. Current version evidence is insufficient, so it selects the launcher. |
| `subagent` | The skill prepares the run, spawns `edikt-reviewer` with `fork_turns="none"`, saves its reply unmodified, then records the verdict. Explicit selection does not establish verified freshness. |
| `launcher` | Starts a separate read-only review process with a scratch Codex home. Unattended and CI invocations use this route. If the sandbox prevents it running, report “not reviewed”. |

Without `fork_turns="none"`, sub-agents inherited the parent conversation, observed on Codex 0.166.0. The native reviewer inherits the session's model, sandbox and permissions; its reading discipline is an instruction, not a read-only permission boundary. The binary validates the relayed verdict but cannot authenticate an author's schema-valid edit or omission. Doctor reports the route in effect and whether freshness is verified.

---

[Get Started — 5 minutes](/getting-started) · [View on GitHub](https://github.com/diktahq/edikt)
