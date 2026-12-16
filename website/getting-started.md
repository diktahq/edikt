---
title: "Getting Started with edikt — Install in 5 Minutes"
description: "Install edikt, run /edikt:init, and govern your Claude Code sessions in under 5 minutes. Automatic standards, specialist agents, lifecycle hooks."
---

# Getting Started

Already running 0.9.1? Follow the [v1 upgrade guide](/guides/upgrading). For a summary of changes and limitations, see the [changelog](/changelog).

## Choose your workflow

Claude Code runs the setup and lifecycle commands below. If your team uses Codex, enable [Codex support](/what-is-edikt#codex-support) during setup. Commit the generated `AGENTS.md` block and project skills. Hooks require separate consent. A Codex session uses its own model selection.

## What you'll have in 5 minutes

After running `/edikt:init`, your project gets:

- **Rules** that the model reads before writing any code — matched to your stack
- **Specialist agents** (architect, QA, security, DBA) you can invoke by name
- **Automatic behaviors** — code auto-formatted on edit, context refreshed each session, decisions captured when you make them
- **A governance chain** — PRD → Spec → Plan → Code, with drift detection

All committed to your repo. Your whole team gets identical governance. New to edikt? Read [What is edikt?](/what-is-edikt) first.

## 1. Install

The quick install below trusts the downloaded script. To check it before running it, follow [Verify the installer](/changelog#verify-the-installer).

```bash
curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash -s -- --ref v1.0.0
```

Installs the v1.0.0 Go launcher (`bin/edikt`) and the versioned payload under `~/.edikt/`. Owner-signed v1 builds verify both downloads with either of two embedded RSA public keys. The one-line install trusts the downloaded script. To authenticate the installer itself, first authenticate both public keys independently, verify `SHA256SUMS.rsa-sha256` over `SHA256SUMS` with either key using OpenSSL, and check the installer digest against that manifest. Upgrade the launcher before fetching a v1 payload. Legacy 0.x releases use Cosign.

The installer asks whether to install globally or into the current project only. Pass `--global` or `--project` to skip the question.

### Or with Homebrew

```bash
brew install diktahq/tap/edikt
edikt install v1.0.0
edikt use v1.0.0
```

Three commands rather than one, because a Homebrew formula installs a **binary** — the launcher — and nothing else. The payload it runs (commands, agents, hooks, rule packs) is a separate download, so `brew install` on its own leaves you with a working `edikt` binary and no `/edikt:*` commands in Claude Code.

`edikt use` is what links those commands into your active Claude profile, which is why it is not optional.

**Upgrading later is two commands for the same reason:**

```bash
brew upgrade edikt   # the launcher
edikt upgrade        # the payload
```

Neither updates the other — `edikt upgrade` downloads `edikt-payload-<tag>.tar.gz`, which ships no binary, and the formula installs only `bin/edikt`. See [Upgrade to v1.0](guides/upgrading.md).

**Switching versions after install:**

```bash
edikt list                 # show installed versions
edikt install <version>    # add a newer version
edikt use <version>        # activate it
edikt rollback              # revert to the previous version
```

For the full upgrade flow with sidecar migration, status checks, and prompts, run `/edikt:upgrade` from inside Claude Code instead. For help switching installed versions, see [Upgrade to v1.0](guides/upgrading.md#payload-version-management).

## 2. Run `/edikt:init` in Claude Code

Open any project in Claude Code — new or existing — and run:

```
/edikt:init
```

Init runs in three steps. You talk to it naturally throughout — no CLI flags, no config files to edit.

---

### [1/3] Scan

edikt scans your codebase automatically — languages, frameworks, linters, existing docs, commit conventions:

**Existing project:**
```
[1/3] Scanning project...

  Code:       Go project, 142 files
              Chi framework, PostgreSQL
  Build:      make build
  Test:       make test
  Lint:       golangci-lint (.golangci-lint.yaml)
  AI config:  CLAUDE.md (34 lines)
  Docs:       3 ADRs in docs/architecture/decisions/
  Commits:    conventional commits detected
  Governance: verikt.yaml detected — architecture pack skipped
```

**New project (no code yet):**

edikt shows the same scan format (with "no source files detected"), then asks:

> What are you building?
>
> Example: "A multi-tenant SaaS for restaurant inventory. Go + Chi, PostgreSQL, DDD with bounded contexts."

Describe your project in a few sentences. edikt infers the stack and architecture from your description.

---

### [2/3] Configure

edikt shows all available rules and agents in one view. Recommended items are checked based on what was detected or described. Everything else is available to toggle on:

```
Rules (✓ = recommended for your stack):

  Base:
    [x] code-quality       — naming, structure, size limits
    [x] testing            — TDD, mock boundaries
    [x] security           — input validation, no hardcoded secrets
    [x] error-handling     — typed errors, context wrapping
    [ ] api                — REST conventions, pagination, versioning
    [x] architecture       — layer boundaries, DDD, bounded contexts
    [ ] database           — migrations, indexes, N+1 prevention
    ...

  Language:
    [x] go                 — error handling, interfaces, goroutines
    ...

  Framework:
    [x] chi                — thin handlers, middleware chains
    ...

Agents (✓ = matched to your stack):

    [x] architect          — architecture review
    [x] backend            — Go patterns
    [x] dba                — PostgreSQL
    [x] qa                 — test strategy
    [x] docs               — documentation
    [ ] security           — OWASP, auth, secrets
    ...

SDLC:
  Commits:    conventional commits (detected from git log)
  PR template: yes (GitHub repo detected)

Toggle items by name (e.g. "add api", "add security"),
or say "looks good" to proceed.
```

One screen. Say "looks good" when you're happy with the selection.

---

### [3/3] Install

edikt generates everything and shows progress:

```
[3/3] Installing...

  ✓ Config          .edikt/config.yaml
  ✓ Project context docs/project-context.md
  ✓ Rules           6 packs → .claude/rules/
  ✓ Agents          5 specialists → .claude/agents/
  ✓ Hooks           .claude/settings.json (9 behaviors)
  ✓ CLAUDE.md       updated
  ✓ Directories     docs/architecture/, docs/plans/, docs/product/
```

---

### Summary

```
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
 EDIKT INITIALIZED
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

  Rules:   6 packs — code-quality, testing, security,
           error-handling, go, chi
  Agents:  5 specialists — architect, qa, backend, dba, docs
  Hooks:   auto-format on edit, context on session start,
           plan injection on every prompt, compaction recovery,
           decision detection on session end

What just changed:

  Before edikt, the model writes code with no project standards,
  no architecture awareness, and forgets everything between sessions.

  Now the model reads your 6 rule packs before writing any code.
  Try it — ask it to write a function and watch it follow
  your project's error handling and testing patterns.

  Commit .edikt/, .claude/, and docs/ to git — your team gets
  identical governance automatically.
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
```

---

## 3. Start working

From this point, every session in this project reads your rules before writing code, knows your project identity, and enforces standards automatically.

**Start the governance chain:**

> "Write a PRD for [feature name]"

The model generates structured requirements with acceptance criteria. Accept it, then continue: "Write a spec for PRD-001", "Create a plan for SPEC-001". Each step feeds the next.

**Capture decisions as you go:**

> "Save this decision"

The model persists it as an ADR with enforcement-grade language. Then say "Compile governance" to update the directives it follows automatically.

**Check governance health:**

> "What's our status?"

The model shows the governance dashboard — rules, agents, chain status, gate activity, signals.

### For teams

One engineer runs `/edikt:init` and commits the generated files. Every teammate using Claude Code gets the same governance automatically — no additional setup. The rules, agents, hooks, and decisions are in the repo.

### Across projects

Run `/edikt:init` in each project. Each gets its own rules matched to its stack, its own decisions, its own agents. The methodology is the same everywhere.

---

## What got generated

```
your-project/
├── docs/
│   ├── project-context.md       # project identity
│   ├── architecture/
│   │   ├── decisions/           # ADRs (with README)
│   │   └── invariants/          # hard constraints (with README)
│   ├── plans/                   # execution plans (with README)
│   └── product/
│       ├── prds/                # requirements (with README)
│       └── specs/               # specifications (with README)
├── .edikt/
│   └── config.yaml              # governance configuration
├── CLAUDE.md                    # managed block in the project root
└── .claude/
    ├── rules/                   # guardrails the model reads automatically
    ├── agents/                  # specialist agents (stack-matched)
    └── settings.json            # project hook settings
```

**Examples of Claude Code hook behavior**

| Behavior | What happens |
|----------|-------------|
| Session refresh | Surfaces what changed since last session |
| Governance check | Validates setup before the model writes code |
| Auto-format | Formats code after every edit |
| Decision detection | Suggests (never requires) an ADR for product architecture choices |
| Plan injection | Injects active plan phase on every prompt |
| Context recovery | Recovers plan + invariants after compaction |
| Agent logging | Logs agent activity, enforces quality gates |
| Rule tracking | Logs which rule packs load each session |

All behaviors are [configurable](/governance/features) — set any to `false` in `.edikt/config.yaml`.

---

**Questions?** See the [FAQ](/faq) or [open an issue on GitHub](https://github.com/diktahq/edikt/issues).

---

## What's next

- [Cheatsheet](cheatsheet.md) — every slash command on one page, with the natural-language phrases that route to each one
