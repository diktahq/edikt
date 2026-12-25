# edikt changelog

## v1.0.1

This release repairs the way from a decision to a compiled rule. In 1.0.0, `/edikt:gov:compile`
was refused by edikt's own write guard, and `/edikt:adr:new` saved decisions under a name edikt
could not find.

### Upgrading from 1.0.0

Update both parts. The commands in this release call a verb that the 1.0.0 binary does not have.

- Update the binary with the 1.0.1 installer or Homebrew, then install and activate the 1.0.1 payload.
- Check that `edikt version --binary` and `edikt version` both report 1.0.1. Start a fresh Claude Code session and run `/edikt:upgrade` in each project.

### What changed

- `/edikt:gov:compile` runs `edikt gov compile`, which writes the index, topic files and skills. Before, the command told Claude to write them by hand, and the write guard refused. If nothing was compiled, or the binary refuses, the command says so and stops. (`bd4280b6`, `91704573`)
- `/edikt:adr:new` saves `ADR-NNN-{slug}.md` in the folder set in `paths.decisions`. Before, the file had no `ADR-` prefix, so the citation check failed and the next decision got the same number. `/edikt:invariant:new` now also uses the configured folder. (`be675078`)
- A decision that replaces another one takes the old one out of force. `/edikt:adr:new` asks whether it replaces the old ADR, and marks that ADR `Superseded by ADR-NNN` once the new one is accepted. Before, both sets of rules were compiled. (`9132a659`)
- `edikt gov compile` and `--check` name every record that still counts although an accepted record says it replaces it. They only report it. (`9132a659`)
- Accepting a new ADR is no longer reported as body drift. The new verb `edikt sidecar record-acceptance` records the accepted text only when nothing but the status changed. Any other change is still reported. (`596e007b`)

### Behaviour changes you can hit

- `/edikt:gov:compile` now runs the `verify:` commands in your sidecars, as `edikt gov compile` always did, and reports the ones that fail. The first compile in a repository prints a notice and trusts it. Set `EDIKT_VERIFY_TRUST_MODE=block` to refuse those commands until you approve the repository with `--trust`, or pass `--skip-verify`.
- `/edikt:adr:new` stops when it finds decisions saved under the old name, such as `001-one-rest-api.md`, and lists the new names. Rename them before you go on. (`2cbd0f35`)
- The `--legacy` option of `/edikt:gov:compile` is gone.

### What to do on upgrade

- Rename decisions saved without the `ADR-` prefix. `/edikt:adr:new` prints the list. If one has a sidecar, rename that too and update its `path:`.
- Run `/edikt:gov:compile`. If it prints `Replaced but still active`, change the status of each ADR it names to the one it shows, then compile again.
- If a decision you accepted on 1.0.0 is reported as `body-drift`, run `edikt sidecar record-acceptance --path <file>`, then compile again. It refuses if more than the status changed.

### Known limits

- After a replacement, the new ADR's path scope still needs approval. Until then its topic's rules do not load by path. Run `/edikt:sidecar:approve`, then compile again.
- The known limits of 1.0.0 still apply.

## v1.0.0

### Upgrading from 0.9.1

Update the binary before running the new commands. Use the 1.0.0 installer
or upgrade the Homebrew launcher, then install and activate the 1.0.0 payload.
Check `edikt version --binary` and `edikt version` before starting a fresh
Claude Code session. Back up your work and run `/edikt:upgrade` in each project.
If directed to `/edikt:migrate`, complete it and run `/edikt:upgrade` again.

### What changed

- New projects leave model selection to the active harness. Agents inherit the session model and headless evaluation uses the host default. Explicit overrides still apply. Codex users are never asked to select a Claude model.
- The v1 installer and launcher accept a manifest signed by either the primary or recovery hardware key. Authenticate both public key fingerprints independently before bootstrapping. Older 0.x releases retain Cosign verification.
- Upgrade checks for an older launcher with `edikt version --check`. Doctor and init read the active version from the versioned installation.
- Optional agents you turn down are recorded in `agents.declined`. A declined agent no longer looks like a customized file.
- Project upgrade installs a missing rule pack declared in `rules:` and respects project overrides.
- Commands avoid positional tokens that Claude Code could replace with arguments before executing a shell snippet.

- Rules could change identity after extraction. Schema 3 gives automatic rules stable `.R<n>` ids and human-added rules separate `.M<n>` ids. (`52e0b4c7`, `fffff59c`, `scripts/loop/briefs/spec027-2-the-merge-in-phasea-restore.md`)
- Governance reviews now tie findings to the original records at the diff base. The binary derives each finding's force and rejects missing or invalid verdicts. Use `/edikt:review` for an explicit review; the CI template is opt-in. (`9f6545da`, `8e787775`, `scripts/loop/briefs/spec028-3-entry-points.md`)
- Agents that read `AGENTS.md` get a generated governance block when Codex is enabled. It addresses any agent and points to the topic rules and skills. Codex also gets authoring and review skills under `.agents/skills/`. (`7b467111`, `fdbbea6d`, `8eb03398`, `e267091f`, `5310553f`)
- Interactive Codex hooks are an explicit opt-in. They add session visibility and a guard for protected managed regions. Doctor reports `OFF`, `UNVERIFIED`, `DEGRADED` or `ENFORCED` from its checks and journal evidence. (`9bfff673`, `cf6eb6cc`, `6cef01fd`, `85bc534f`, `scripts/loop/briefs/spec031-9-doctor-states.md`)
- Always-loaded instructions are shorter. The CLAUDE.md block keeps the instructions that change how the agent works. Rejected-option rules return to their topics; retired-record pointers move to a scoped `retired.md`. (`1d03feab`, `8f622106`, `scripts/loop/briefs/retired-register-out-of-core.md`)
- The v14 extractor captures more than the sidecars it replaces, not everything, short documents lose the most. On five tuning documents, three runs covered 184, 184 and 179 of 233 obligations, against 164 for the previous sidecars. On five unseen documents, one extraction per document covered 129 of 202 obligations, against 118. These counts come from model judges; labels were not all spot-checked. (`docs/internal/reviews/raw/2026-11-14-v14-benchmark/README.md`, `docs/internal/reviews/raw/2026-11-15-v14-holdout/README.md`)
- Compaction could lose the project's invariant instructions or resolve the wrong root. The hook now re-delivers invariant statements and resolves the project root without using the global config. Stop notices arrive with the next prompt instead of forcing the agent to continue. (`99bb2ffa`, `0fae59a2`, `0ffe0738`)
- Worktree hooks could refuse isolated worktrees or silently share the current checkout. The broken WorktreeCreate and WorktreeRemove hooks are removed; upgrade removes their stale registrations. (`a347298d`)
- Upgrade now checks maintenance work even when the project is already pinned to the installed version. A run with nothing to change asks no confirmation. Failed probes and copies are reported as failures, and stale-plan cleanup keeps the last sidecar copy. (`397f1177`, `434b3349`, `7a8491a5`, `932d5ecb`)
- Init and upgrade handle a symlinked CLAUDE.md. They also handle CLAUDE.md and AGENTS.md resolving to the same file. (`5097afa7`, `182247e4`)
- `gov check-rules` reports wording problems with rule, record and finding counts. `gov reextract` can replace a rule's wording under its existing id. (`c23bd836`, `scripts/loop/briefs/spec027-4-the-one-time-check-report-and-retranslate-mode.md`)
- Doctor names path globs that match no file, records that reach no surface, missing rule sources and duplicate rule ids. A verification run that executes no tests reports unmeasured. (`34a68e6d`, `4c612d48`, `39155649`)

### What to do on upgrade

- Update the installed edikt binary first, then run `/edikt:upgrade` in each project. Older binaries without `migrate to-v3` are now reported as missing that capability. (`84d3c841`, `scripts/loop/briefs/upgrade-older-project-path.md`)
- Follow `/edikt:migrate` if upgrade finds artifacts that need lifting or conversion. Once none remain, upgrade applies `migrate to-v3`. This migration adds ids without a model call and preserves existing text and approvals. Review named source-matching cases; `--dry-run` previews the report without writing. (`398e28e8`, `scripts/loop/briefs/spec027-3a-edikt-migrate-to-v3.md`)
- For an edited CLAUDE.md block, choose replace or keep. Replacement saves the old block under `.edikt/state/` before writing. Without a human answer, upgrade keeps it. Upgrade ends with `gov compile`. (`f1f5cebf`, `scripts/loop/briefs/upgrade-replace-or-keep.md`)
- Upgrade repairs rejected permission values in project settings and asks before repairing user settings. Full settings installation refuses to overwrite an edited permissions block without `--overwrite-permissions`. Managed-permissions records are kept per settings file. (`50b9a70b`, `bc358068`, `docs/internal/reviews/2026-10-30-brain-028-specs/DECISIONS.md`)
- Enable Codex hooks only if you want them. Upgrade does not opt existing projects in. Enabling them adds folder-trust and hook-trust prompts. New projects with no review-mode signal default to `standard`; the agent-to-agent review route has a separate switch. (`scripts/loop/briefs/spec031-11-init-and-config-opt-in.md`, `6ca40250`, `f10e46b1`)

### Known limits

- How a human-added field survives when the extractor regroups rules is undecided. This includes manual directives, suppressions and approvals. (`docs/internal/reviews/2026-10-30-brain-028-specs/DECISIONS.md`)
- Extractor work remains: choose source spans that occur once, tighten force for confirmation outcomes and unbuilt capabilities, set a rule-count floor for short documents, and recover plain-statement coverage. (`docs/internal/reviews/2026-10-30-brain-028-specs/DECISIONS.md`)
- On Codex CLI 0.177.4, Edikt blocked a protected patch and reported a shell rewrite at the next session. The reviewer found the planted violation, but encrypted prompts prevented independent verification of context isolation. Automatic routing keeps the launcher. Explicit sub-agent review requires a byte-preserving file writer. A changed or unverifiable reply must be reported as unreviewed.
- The review-mode experiment remains deferred. Existing review settings stay in effect.
- Unattended-run wording depends on EXP-012, which has not run. The runner is prepared; no result is claimed. (`scripts/loop/briefs/exp012-runner.md`, `docs/internal/reviews/2026-10-30-brain-028-specs/DECISIONS.md`)
- Codex shell writes are detection only. Hooks do not launch reviews, and sidecar `verify` commands remain hints rather than gates. (`scripts/loop/briefs/spec031-9-doctor-states.md`, `scripts/loop/briefs/spec031-11-init-and-config-opt-in.md`)

## v0.9.1 (2026-10-11)

**0.9.1: edikt now says what state the extraction contract is in, where it matters.** 0.9.0
ships extraction contract v11, which edikt's own validation record lists as rejected, and
nothing said so where you act on it: `/edikt:upgrade` installed it without a word, `edikt
doctor` recommended `:compile` as the plain remedy for a missing sidecar, and the three
per-artifact compile commands ran it silently. Only `gov reextract` reported the state. Upgrade,
doctor and the compile commands now report it, from one source, so they cannot disagree.

**This release still ships extraction contract v11, and it is still rejected.** Nothing here
validates a contract. Compiling a sidecar for a new or edited artifact still works; review the
result against the prose before you rely on it. `gov reextract` still refuses.

### Upgrading from 0.9.0

- Run `/edikt:upgrade` in each project. The first upgrade from 0.9.0 does not show the new
  contract lines: that run uses the 0.9.0 command that is already loaded. Run `/edikt:upgrade`
  once more, or `edikt doctor --contract-state`, to see them.
- An existing project's CLAUDE.md block gains the "Before Recording a Decision" section (below).
  If you have not edited the block, upgrade updates it without asking. If you have, it still
  asks.
- Nothing else needs a change. The extractor template is the same file as in 0.9.0, so an
  upgrade does not replace your project's extractor.

### Behaviour changes you can hit

- **The project's extractor always wins.** The contract version, the model and the contract
  digest all come from the project's `.claude/agents/sidecar-extractor.md` when that file
  exists. The profile's copy is consulted only when the project has none. Two copies that
  declare different versions no longer refuse; the project's is the answer.
- **A project extractor that exists but cannot be used is never answered for by the profile's
  copy.** An extractor with no `prompt_version`, a malformed one, an unreadable one and an empty
  one all leave the contract state unmeasured. `gov reextract` refuses, and a compile's plan
  step refuses, each naming the remedy. Before, the profile's extractor was used silently.
- **`prompt_version` must be a plain positive integer.** `4.9`, `04` and `"11"` are refused as
  unmeasured. `4.9` used to read as version 4 and report "validated".
- **A refusal for an extractor that cannot be resolved leads with the contract line and its
  remedy on a line of its own,** and the detail follows beneath it.
- **`edikt gov compile` prints a refused plan once.** The two-line refusal used to appear twice
  on stderr, as it did in 0.9.0.
- **A testable plan phase no longer needs a command on every criterion.** `/edikt:sdlc:plan`
  writes a criterion whose evidence is observed or judged without a `verify`, and tells you never
  to invent one. `edikt verify` then refused the whole criteria file ("testable phases require a
  verify command"), so a plan could follow the command or load, not both. It now loads. A
  criterion with no `verify` in a testable phase is reported as `unmeasured: no verify command`,
  never as passed, and `edikt verify <plan> --phase N` exits non-zero while any criterion is
  unmeasured, so such a phase is not marked done by the runner. Recording a person's verdict on
  an observed or judged criterion is not in this release. If you relabelled a phase to get past
  the refusal, you can label it `testable` again. Run `/edikt:upgrade` to refresh the project's
  copy of the schema.

### Changed

- **`edikt doctor --contract-state [--agent-file <path>]`** prints one line: the contract's
  version and whether it is validated, rejected, has no entry in the validation record, or is
  unmeasured. Exit 0 means validated, 10 rejected or no entry, 11 unmeasured. It is never
  refused by the version gate or the front door, and it writes nothing. `--agent-file` reports
  a named extractor file (for example a template) instead of the installed one.
- **`gov reextract --status --json` gains `contract_state`** (`validated`, `rejected`,
  `unrecorded` or `unmeasured`). `contract_validated` is unchanged and equals
  `contract_state == "validated"`.
- **Doctor prints the contract's state directly under every compile remedy it gives** when the
  contract is not validated: the missing-sidecar error, the delivery-gaps finding, and the
  rejected-options note, as a `contract: …` line. When the contract is validated the output is
  unchanged from 0.9.0.
- **`/edikt:adr:compile`, `/edikt:invariant:compile` and `/edikt:guideline:compile` report the
  contract before they plan.** Compiling one artifact stays allowed under a contract that is not
  validated: the command shows the line first, carries on, and repeats it in the confirmation
  with a reminder to review the sidecar against the prose. Under a validated contract it says
  nothing. All three now accept `--bootstrap`, which the first compile of an artifact
  with no sidecar needs and which the commands used to tell you to pass and could not accept.
- **`/edikt:upgrade` shows two contract lines in its summary, before the confirmation:** the
  extractor installed now, and the template this version ships. They print on every run that
  reaches the summary, including when the extractor is already up to date.
- **`/edikt:upgrade` installs and reports more accurately.** An agent is reported installed only
  when its copy succeeded. The shipped governance-authoring skill now installs with the write
  guard active, byte for byte, where the guard used to deny the write. An unedited CLAUDE.md
  block is updated without asking, including a block that matches an earlier shipped template;
  `/edikt:init` now writes the record upgrade uses to tell whether the block was edited.
- **Every unmeasured state says what to do next.**
- **The always-loaded instructions gain "Before Recording a Decision".** Before suggesting or
  writing an ADR, an invariant or a guideline, Claude loads the governance-authoring skill and
  applies its gates. The usual answer is to record nothing. `/edikt:capture` and the session
  sweep gate every candidate, invariants included, and name the gate that fails. Phrases such as
  "record this" and "that's a hard rule" now go to capture rather than straight to a command
  that writes a record.

### Contributing

- **Pull requests are now welcome.** `CONTRIBUTING.md` says how one lands, which checks run in
  the public repository and which do not, and how to report a vulnerability privately. The
  repository now carries `mise.toml` and `lefthook.yml`, so the lint checks run locally.

### Corrections to 0.9.0's notes

- 0.9.0 said work on a validated contract "continues in 0.9.1". It continues in 0.9.2.

### Known issues

- **`gov reextract` still refuses.** The shipped contract, v11, is rejected in the validation
  record. Compiling a sidecar for a new or edited artifact, and `gov compile`, still work. Do
  not work around the refusal with `--skip-fixture-proof`; that flag is for the validation run
  itself.
- **Under Claude Code's Bash sandbox, some steps fail and must be re-run outside it.** The
  sandbox does not let a shell command write `.claude/agents/`, `.claude/skills/` or
  `.claude/settings.json`. Steps of `/edikt:upgrade` and `gov compile` that write there from a
  shell command fail under it. Re-run that step outside the sandbox. A fix is planned for 0.9.2.
- **Five other commands that dispatch the extractor do not print the contract line:**
  `/edikt:gov:compile`, `/edikt:migrate`, `/edikt:adr:new`, `/edikt:invariant:new` and
  `/edikt:guideline:new`.
- **On a compile, the contract line is relayed by the model.** The command tells Claude to print
  it first and to repeat it word for word in the confirmation, and it did so in the release
  check. Its timing and wording can still vary between models and runs. `edikt doctor
  --contract-state` always prints it. A delivery that does not depend on the model is planned
  for 0.9.2.
- **Arguments passed to a command can overwrite `$0`, `$1`… inside it.** Claude Code replaces
  those tokens in a command file with the command's arguments. With `/edikt:upgrade --offline`,
  one awk expression in the rule-pack step is rewritten, and prices in `/edikt:sdlc:plan`'s
  model table are garbled. Present in 0.9.0. Claude usually works around it; if a step of
  upgrade fails on a malformed awk command, re-run `/edikt:upgrade` without arguments.
- **`/edikt:upgrade` installs the always-installed agents before it shows the summary,** not
  after the confirmation.
- **`edikt doctor` can report one artifact as missing its sidecar when it is not.** This happens
  for an artifact carrying the `edikt:migration:skip` marker: one of doctor's checks honours the
  marker and another does not.

### edikt's own test suite (for maintainers)

Nothing in this section affects your projects unless it says so. edikt's own test suite does not pass in full on this release. Each failing suite is listed
here with its cause. The security and hook suites pass in full; they are the only enforcement
INV-003 and INV-006 have, so they are never waived.

- **`extractor-contract-validated`**: fails because the shipped contract is not validated.
  This release ships v11 and the validation record lists it as rejected; a validated contract is
  planned for 0.9.2.

- **`spec-plan-coverage`**: 160 requirements across SPEC-008, SPEC-009, SPEC-011 and SPEC-025
  are not yet covered by any acceptance criterion in their plans, and two plans point at a spec
  file that does not resolve. The check is correct; the remaining backfill is still to do. No
  effect on your projects.

- **`release-plan-set-complete`**: fails while any phase planned for this release is still
  open. The only open one is the phase that closes the release, so this clears when the release
  is done. No effect on your projects.

- **`corpus-gates`**: three findings in edikt's own governance. The anchor check still counts
  unmeasured anchor drift as a failure: `gov compile --check` now prints the real stale count
  instead of a hardcoded `0`, but the check has not been switched to read it. Three proposed
  ADRs have no sidecar and are counted as unmeasured rather than skipped. Two directives
  contain unresolved bare ordinals. No effect on your projects.

- **`corpus-coverage`**: ADR-054 was superseded by ADR-085 after the coverage baseline was
  taken, and the check has no way to accept an artifact leaving the corpus legitimately. One
  behavioral verify in edikt's own governance is still waiting for human approval, and the
  check counts it on purpose. No effect on your projects.

- **`check-anchor-provenance`**: ADR-086's five directives and prohibitions state obligations
  that their recorded source quotes do not contain. Known and not fixed. Affects edikt's own
  governance only.

- **`consumer-migration`**: the `doctor` issue listed under Known issues above, and
  `delivery-map.yaml`'s header still refers to a "ROUTING TABLE" that no longer exists.

- **`globmatch-python-parity`**: fails only on a machine that once ran edikt's Python
  integration tests, because a leftover `test/integration/.venv/` gets scanned. It passed in the
  0.9.1 release run, on a checkout without that directory. Not a product defect.

- **`integration`**: the 0.9.1 release run skipped this tier. It needs a logged-in Claude Code
  profile, which the release run did not have. In 0.9.0, 21 of these end-to-end tests failed
  inside edikt's full test run and passed when run on their own, because the test runner
  isolates `CLAUDE_CONFIG_DIR` so no test can touch a real Claude profile, which leaves them
  with no credentials. That is not fixed in this release. Not a product defect.

## v0.9.0 (2026-10-10)

**0.9.0: write-time governance retired.** edikt no longer injects rules or blocks edits while
Claude is writing. Compiled rules reach Claude through the always-loaded core file and the
per-topic files, and the work is checked once, at the end of each plan phase.

### Upgrading from 0.8.x

- Run `/edikt:upgrade` in each project. It removes the two retired hooks from
  `.claude/settings.json` and prunes stale plans. Until you run it, Claude Code reports two
  missing hook commands and carries on.
- Run `edikt doctor` afterwards. An accepted ADR, invariant or guideline with no sidecar is
  now an error, and doctor names the compile command for each one.
- Scripts and CI that call `edikt` verbs which change files must set `EDIKT_INVOKER=ci`.
  Without it they exit 4.
- If you gated CI on `gov compile` failing when a directive's `verify:` fails, gate on
  `edikt verify` instead.
- `edikt verify all` now deletes old reports under `.edikt/state/verify/`. That directory is a
  cache, not an archive.
- If you installed with `install.sh` while `CLAUDE_CONFIG_DIR` was set, re-run the installer
  for your version. Your commands and hooks may be in the wrong Claude profile.

### Breaking

- **`edikt doctor` reports a missing sidecar as an error.** An accepted ADR, invariant or
  guideline with no `*.edikt.yaml` beside it was a warning and is now an ERROR. Doctor names
  the right command for each id: `/edikt:adr:compile`, `/edikt:invariant:compile` or
  `/edikt:guideline:compile`. It does not suggest `gov compile`, which only merges sidecars
  that already exist and would exit 0 having written nothing. A project that was green on
  0.8.x can turn red here with no change to its governance. `proposed` artifacts are still
  not counted.

- **`edikt verify all` deletes old reports.** It keeps the newest runs for each id under
  `.edikt/state/verify/`, removes the rest, and prints how many it removed. Plan-phase reports
  (`<plan>-phase-<N>-*`) are never touched. Before, every run added a report pair and nothing
  removed any. On edikt's own repository that reached 135,919 files and 1.1 GB, and `doctor`,
  which scans the directory, took 42 seconds. After the change: 2,937 files, 24 MB, and
  `doctor` in 4 seconds. The directory is gitignored and only the newest report per id is ever
  read.

- **Write-time governance is retired (ADR-083).** Nothing is injected into a `Write` or
  `Edit` any more, and nothing is denied, warned about or annotated when an edit lands.
  - `gov compile` no longer writes `.claude/rules/governance/directive-index.yaml`. Every
    path-scoped directive now sits in its topic file, or in the topic's skill package when
    the topic has no scoped rules file. An empty Directives region in a topic file means the
    topic has no directives.
  - `delivery-map.yaml` stays, as the record of which directive covers which path.
  - `PreToolUse` now does one thing: the INV-005 managed-region guard (`pre-tool-use.sh`).
    It exempts the `sidecar-extractor` agent, identified by the host's `agent_type` on the
    payload (INV-021), never by an environment variable.
  - `verify-gate.sh` and `inject-directives-pre.sh` are removed. The retired-hook window: if a
    0.8.x project's `.claude/settings.json` still registers them after the binary upgrades,
    Claude Code reports a missing hook command and continues; `edikt hook run` logs
    `unregistered-hook-name`; and `edikt doctor` reports `registered hook retired in this
    version — run /edikt:upgrade`. `/edikt:upgrade` removes both entries and prints `removed
    verify-gate.sh` and `removed inject-directives-pre.sh`.
  - The config keys `features.evidence-gate`, `hooks.injection.bounce_budget` and
    `hooks.injection.dedup_scope` controlled the retired hooks. They are no longer read, and
    `/edikt:config` no longer lists them.
  - INV-018, which stops the number and strength of directives reaching the model from
    dropping unnoticed, now measures the surfaces that remain: the core file, each topic file
    and each skill package.

- **`gov compile` no longer fails when a directive's `verify:` fails (a deliberate demotion).**
  The verify still runs and prints its report. The exit code now says only whether the compile
  succeeded. The check that counts is the phase-end verifier, `edikt verify <plan> --phase N`
  (ADR-083). If you gated CI on `gov compile` catching a failing verify, gate on `edikt verify`
  instead.

- **Undeclared calls to file-changing verbs are refused (ADR-084).** When a protected
  `edikt` verb runs with stdin that is not a terminal and no `EDIKT_INVOKER` matching
  `^(/edikt:[a-z][a-z:-]*|ci|bench)$`, it exits 4 and names the slash command to use instead.
  A real terminal always proceeds. Scripts and CI must declare themselves; `EDIKT_INVOKER=ci`
  is the form for automation. Every call that proceeds is logged with `invoked_by`, or
  `direct` when a terminal let it through undeclared. This is steering, not authentication:
  the value is self-declared.

- **`phasea verify` has a new exit code 6.** Exit 5 still means the retry budget is spent.
  Exit 6, DIVERGED, means at least one item stopped because it was getting worse, with
  attempts left. They need different responses: re-planning will not help a diverging item.
  Exit 7 also has its own meaning: the pinned state was never restored after a fan-out, so
  the run is judging a corpus missing everything a human pinned. Callers that only check zero
  versus non-zero are unaffected.

- **`edikt doctor` reports behavioral verifies nobody approved.** A behavioral verify is a
  claim a machine cannot check, so it carries `human_approved_at`, the time a person accepted
  it. Entries without one now add to doctor's warning count and are each named with the fix,
  `edikt sidecar approve`. CI that asserts on doctor's warning count will see it change.

### Changed

- **The sidecar-extractor gets 20 turns instead of 8.** (#8.) Long artifacts ran out of turns.
  The agent file changed, so plans written before the upgrade are stale and get re-planned,
  and `doctor` prints one INFO contract-drift line per sidecar. The extraction contract
  (prompt_version 11) is unchanged.

- **The compile commands handle a failed extraction the same way.** (#7, #8, #11.) This
  covers `/edikt:gov:compile`, `/edikt:gov:reextract`, `/edikt:migrate` and `/edikt:adr:new`.
  - An extraction has stalled when the extractor's final response is anything other than the
    single `SIDECAR WRITTEN` line. The stalled item is passed to `phasea verify --stalled`.
  - Counts (status, `anchors_valid`, `anchors_whitespace_only`, `needs_review`) come from the
    receipt, never from what the extractor says it did.
  - Restore writes `paths:` and `paths_approval:` back as they were. If the extractor says
    scope was lost or needs `sidecar approve --kind paths`, ignore it.
  - Re-planning over an unclosed earlier plan is refused.
  - A retry is a correction pass whose only change is the receipt's `correction_prompt`. The
    old rule to re-dispatch identical fields contradicted this and is gone.
  - Restore detects a sidecar the extractor never wrote. `lossless-loss` can come from any
    re-extraction. The concurrency line reads write times that restore records.
  - `/edikt:migrate` applies the empty lift only to artifacts with an in-body block (a v1
    sidecar converts without loss), re-dispatches a non-lifted item without the migrate
    suffix, prints the compile grade out of 10 (it said "/100"), and no longer mentions
    `--on-loss=auto`, which never existed.

- **ADR suggestions are only suggestions, and only for product architecture.** (#10.)
  `/edikt:capture`, `/edikt:session`, `/edikt:status` and the architect agent no longer
  suggest ADRs for implementation details, build tooling that does not ship, local setup or
  experiments. A missing ADR never blocks a build or a review. `/edikt:adr:new` is unchanged.
  Run `/edikt:upgrade` to get the new architect agent.

- **Migration lives in one command, `/edikt:migrate`, and depends only on an artifact's
  state.** An artifact needs migrating when its `.md` still has an in-body directive block or
  its sidecar is still `schema_version: 1`. The pinned version and the launcher's history play
  no part.
  - `/edikt:migrate` carries the whole procedure: the lift with its dry-run check, the proof
    that nothing was dropped, the recompile, and the regression-manifest flow that used to be
    `/edikt:sidecar:regenerate`.
  - `/edikt:upgrade` only detects that migration is needed and hands off. Compile, doctor and
    init refuse with the same pointer.
  - The extractor has no migration rules of its own. `/edikt:migrate` adds them only when it
    dispatches a lifted artifact.
  - The proof that nothing was dropped moved into `edikt phasea verify`. It compares the
    output with the pre-dispatch snapshot and records `lossless-loss` (retryable) or
    `lossless-unmeasured` (never a pass). `--on-loss=accept` passes the item and records the
    loss on the receipt.
  - `migrate lift` and `migrate to-v2` can be run by users.
  - `edikt dev link` builds the launcher from the linked tree with its version stamp and
    refuses a tree with uncommitted changes.
  - `edikt doctor` shows a registered hook whose command path does not exist as 🔴.

- **Version comparison follows semver, and a channel name is no longer read as a number.**
  The launcher used to read the leading digits of each version field, so `dev`, an empty
  string from a failed fetch, and `0.8.0-rc1` all became numbers and were compared as if they
  meant something. Ordering now follows semver 2.0.0, including pre-release suffixes. What you
  will see:
  1. The pin warning no longer tells a `dev` install that its pin is ahead of it, or warns it
     off `edikt upgrade-pin`. A channel and a release are reported as not comparable.
  2. `edikt upgrade` refuses a channel install by saying the versions are not comparable, and
     a `1.x` release no longer looks like a cross-major upgrade from a dev checkout.
  3. A pre-release now sorts before its release, so a project on `0.8.0-rc1` sees `0.8.0` as
     newer and upgrades to it. Before, it was told it was up to date. The guard that should
     stop this from replacing a locally built payload is not in this release, so an rc install
     currently upgrades whatever its payload came from.

### Fixed

- **`gov compile --check` and `--dry-run` no longer rewrite sidecars.** (#9.) They did,
  including when run by `/edikt:adr:review`, `/edikt:invariant:review` and `/edikt:gov:review`,
  and they dropped the `$schema` header while reporting `0 stale`. Anchor drift that autorepair
  could fix is now reported as `stale:` and fails the check (JSON `phase_a.repairable_ids`).
  Run `edikt gov compile` to apply the repair. A full compile keeps the schema header and
  repairs only the matched text. `--trust` is refused together with `--check`.

- **A re-requested extraction gets a new plan id.** (#11.) This affects
  `phasea plan --artifact`, the per-artifact compile commands and `gov reextract`. A
  re-request used to reuse a consumed or FAILED plan's id. It now gets a successor plan and
  says which plan it replaces. `phasea plan` refuses before dispatch when the latest plan for
  an item was never closed (dispatched and not restored, mid-retry, or FAILED), and names the
  plan and the fix. Restore refuses a FAILED plan. Pre-dispatch pins can be written only once.
  Every plan id changes once on upgrade; plans already in progress keep their own id.
  **Recovery:** if a 0.9.0 development build damaged a sidecar (missing `body_digest` or
  `extractor_model`), copy `.edikt/state/phasea/<plan>.pins/<item>.yaml` back over it, or
  `git checkout` it, and re-run the compile command.

- **An extraction that writes nothing is reported as missing.** (#8, #11.) Usually the
  extractor ran out of turns. Restore used to stamp the old sidecar as fresh and verify
  accepted it as ok, which hid the body-drift signal and, under `gov reextract`, marked the
  item done. The item is now `output-missing`, or `stalled` when the caller passes
  `--stalled`. `phasea verify`'s concurrency line uses extractor write times recorded by
  restore, and says `concurrency: not measured` when there are none. `phasea plan` prints the
  extraction contract's validation state on stderr when the contract is rejected or not
  recorded (exit 0).

- **A quarantined item reaches verify with its fault and a correction prompt.** (#7, #11.)
  Restore quarantines an output it cannot accept. Verify used to call that `output-missing`,
  so the retry had nothing to correct. It is now `anchor-invalid`, `length-exceeded`, or
  `schema-invalid` with its axis (`parse`, `overclaim`), judged from the quarantined copy.
  - The correction prompt names each fault by the parent's line range.
  - A fault that is only whitespace comes with the parent's exact bytes, and the receipt counts
    these separately as `anchors_whitespace_only`.
  - The receipt also counts `needs_review` entries. Report that count from the receipt.
  - The INCOMPLETE next step no longer says to re-dispatch "verbatim". It says to re-dispatch
    as a correction pass with the item's `correction_prompt`.

- **Every re-extraction is checked for dropped directives.** (#11.) Before, only items lifted
  by migration were checked. A directive or prohibition that the new output dropped while its
  source text is still in the artifact is now `lossless-loss` (retryable). The
  `correction_prompt` names each dropped body and the parent lines it came from.
  `--on-loss=accept` records the loss and lets the item pass. A body whose anchors moved is
  matched by its words, and the message says the weaker check decided. A body whose source
  text was removed from the artifact is reported as `source-removed`, not failed. The
  INCOMPLETE next step says an `output-missing` or `stalled` item is re-dispatched as a fresh
  extraction.

- **Restore no longer calls unapproved `paths:` "approved".** (#11.) Paths with no approval
  receipt are still carried forward, now labelled as unreceipted, or as covered by a receipt
  that no longer matches them. `gov reextract restore-pinned` labels them the same way. If
  the extractor writes `paths:` on a sidecar that had none, `phasea restore` removes it and
  says so. A receipt that first appears in the extractor's output is not an approval. Scope is
  added only through `proposed_paths` and `edikt sidecar approve --kind paths`.

- **Upgrading to 0.8.0 left five agents uninstalled, and governance quietly stopped.**
  `edikt upgrade` compared each surface with what the project already had, not with what the
  version declares, so an agent added in a later release was never installed. Nothing
  reported it.

  **Affected:** projects that reached 0.8.0 by running `edikt upgrade`. Fresh installs are
  not affected, because `init` installs every agent.

  **To check:** run `ls .claude/agents/` and confirm these five are present:
  `sidecar-extractor`, `governance-verifier`, `post-flight-synthesizer`,
  `compile-quality-grader` and `cheat-rate-adversary`. The full list is the `always:` list in
  the payload's `templates/agents/_registry.yaml`.

  **What breaks without them:** each is called by name from `.claude/agents/` or
  `~/.claude/agents/`, and a missing one fails without an error. `sidecar-extractor` alone is
  called from 14 commands, so `gov compile` skips extraction and reports no failure. Copy the
  missing files from the installed payload's `templates/agents/`, or re-run the installer for
  your version.

  `edikt doctor` now reports this under **Upgrade Manifest Drift**, counted against the
  registry. It reads the manifests directly, so it does not depend on an upgrade running.
  The lasting fix is INV-019, below.

- **Retired hooks stayed registered.** Upgrade only removed a retired hook's registration once
  its script was gone, and nothing ever deleted the script, so the removal never ran. A
  `PreCompact` hook retired before 0.8.0 was still registered after a 0.8.0 upgrade. `doctor`
  now reports it. The removal itself is not fixed in this release.

- **Upgrade no longer installs `evaluator-headless.md` into `.claude/agents/`.** It copied the
  file there and reported `✓ Installed`, but nothing reads it from that location: it has no
  frontmatter, is never called by name, and every caller loads it from the install root. The
  copy and its report line are removed. Nothing else changes.

- **`install.sh` now installs into the profile `CLAUDE_CONFIG_DIR` selects.** Claude Code picks
  its profile with `CLAUDE_CONFIG_DIR`, and the edikt binary checks `CLAUDE_HOME`, then
  `CLAUDE_CONFIG_DIR`, then `$HOME/.claude`. The installer skipped `CLAUDE_CONFIG_DIR`, so
  commands and hook registrations went to a profile Claude Code was not reading. Nothing
  failed; the commands simply were not there, and `doctor` reported the right location while
  the files sat in another. The binary could not correct it, because the installer passed its
  wrong answer down as `CLAUDE_HOME`, which wins.

  Homebrew installs were not affected: `brew install edikt` ships only the binary, and
  `edikt use` links the commands through the full lookup. **If you installed with
  `CLAUDE_CONFIG_DIR` set**, re-run the installer for your version.

- **`edikt gov grade-compile` works outside edikt's own repository.** (#11.) This also fixes
  `/edikt:migrate` step 4 and `/edikt:gov:grade-compile`. `--print-inputs` looked for its
  rubric, schema and grader template only in `.edikt/templates/` and `templates/` under the
  current directory. `templates/` exists only in a checkout of edikt, so on any other project
  it exited 1 and the grader never ran. It now looks in the project's `.edikt/templates/`,
  then the installed payload, and works from a subdirectory.
  - `gov benchmark cheat-rate` (adversary template, baseline pack) and `edikt doctor`'s agent
    registry use the same lookup.
  - A project's `.edikt/templates/agents/_registry.yaml` now overrides everything else. It
    used to lose to a `templates/` directory beside it.
  - Inside edikt's own checkout the installed payload now comes before the repository's
    `templates/` (ADR-005). Set `EDIKT_ROOT` to the checkout to use its `templates/` instead.

- **Settings repairs change the file they name, hook paths can be portable, and the pin
  warning is quieter.** (#11.)
  - `/edikt:upgrade` finds user settings through `CLAUDE_CONFIG_DIR`.
  - `edikt install settings --repair --project` repairs the project's `.claude/settings.json`.
    Upgrade uses it, and asks before changing user-level settings.
  - A repair of only the status line no longer needs `EDIKT_HOOK_DIR`.
  - Project settings may use `$HOME/.edikt/hooks` or `"$CLAUDE_PROJECT_DIR"/.edikt/hooks` as
    the hook path.
  - The version-pin warning no longer prints inside hooks, or for a `dev` pin. `edikt doctor`
    reports pin drift instead.
  - The session-memory path follows `CLAUDE_CONFIG_DIR`.
  - `edikt doctor` names the repair for the file it flagged: `--repair --project` for the
    project's file, plain `--repair` for the user-level one. The repair writes through a
    symlinked settings file instead of replacing the link.
  - INV-006's `EDIKT_HOOK_DIR` entry has a dated amendment with the allowlist that is actually
    enforced.

- **The phase-end evaluator and post-flight work with an OAuth login.** (#12.) Both ran
  `claude --bare`, which reads credentials only from `ANTHROPIC_API_KEY` or `apiKeyHelper`.
  Under an OAuth login every automatic phase-end evaluation came back BLOCKED. The evaluator
  now runs with `--safe-mode`. Post-flight runs a slash command, which `--safe-mode` turns
  off, so it disables hooks with `--settings '{"disableAllHooks":true}'` instead. Neither can
  re-trigger the Stop hook. The headless runs in `/edikt:sdlc:plan`, `/edikt:doctor` and
  `/edikt:gov:benchmark` also use `--safe-mode` now. When the evaluator cannot log in and
  `CLAUDE_CONFIG_DIR` is set, the message no longer blames that variable. It points at an
  installed hook that still uses `--bare` and tells you to run `edikt upgrade`.

- **The active plan's name shows again for plans with frontmatter.** (#13.) The prompt hook
  and the post-compact message printed `Active plan: .` for any plan made from
  `/edikt:sdlc:plan`'s template. The frontmatter pushed the `# Plan:` heading past the five
  lines that were searched. The search now starts after the frontmatter, and the frontmatter's
  `id:` is used when there is no heading.

- **`/edikt:adr:new` can accept the ADR it creates.** (#14.) It compiles the new ADR while the
  ADR is still `status: proposed`, and marks it accepted only once that compile verifies.
  `phasea plan` refused every proposed ADR, so this could never succeed.
  `phasea plan --artifact … --bootstrap` now accepts a proposed ADR that has no sidecar yet.
  Rejected and superseded ADRs are still refused, and so is a proposed ADR without
  `--bootstrap` or with a sidecar already present.

- **`edikt doctor` no longer reports anchor drift on superseded artifacts.** Compile ignores the
  sidecar of a superseded guideline, or of an ADR whose status line reads "Superseded by", but
  doctor still checked its anchors and told you to regenerate it. Doctor now skips the same
  artifacts compile skips, and says so.

- **`edikt doctor` finds the script in a hook command with an interpreter or arguments.** A hook
  registered as `bash '<path>/hook.sh' session` was reported as "does not resolve to a file"
  even when the script existed, because doctor checked the whole command as one path. It now
  reads the command the way the shell does and checks the script it runs.

### Added

- **INV-019: upgrade works from the version's manifest, in all three directions.** It updates
  what is out of date, installs what the version declares and the project lacks, and removes
  what the version retired when edikt can show it owns the file. Hooks already worked this way;
  every other managed surface did not, which is how the missing-agents bug above happened. The
  invariant is compiled and enforced, so a surface added to upgrade later cannot skip a
  direction.

- **Extractions record which model and contract produced them, and stale plans say why they
  are refused.**
  - `phasea verify` writes `extractor_model` and `extractor_contract` onto an ok item's
    receipt and sidecar: the model that ran, and a hash of the exact agent definition it ran
    under. Both read `unrecorded` when the host reports neither.
  - A plan in `.edikt/state/phasea/` can be refused for three reasons, and the message names
    which: a **schema version** gap (`plan file … was written by schema vN; this binary writes
    vM — run /edikt:upgrade`), a **prompt_version** gap (the extraction contract changed
    between plan and verify), or a **contract digest** gap (the extractor agent's file changed
    between plan and verify at the same prompt_version, for example a prompt edited and then
    reverted).
  - `/edikt:upgrade` runs `edikt phasea prune-stale`, which removes unconsumed plans written
    by an older schema and names each one. Consumed plans and plans at the current schema are
    left alone.
  - `edikt doctor` reports extractor model and contract drift as information, and a failed item
    on an unconsumed plan as 🔴. One cause is an `extractor.model` pin the host rejected.

### Known issues

edikt's own test suite does not pass in full on this release. Each failing suite is listed
here with its cause. The security and hook suites pass in full; they are the only enforcement
INV-003 and INV-006 have, so they are never waived.

- **`extractor-contract-validated`**: `gov reextract` refuses to run. The extraction contract
  in this release has not been validated, and `gov reextract` refuses an unvalidated contract.
  That refusal is deliberate. Re-extraction rewrites every sidecar in your corpus through the
  new contract, so it is the one place an unproven contract could do damage you cannot undo.
  Every contract since v4 that was tested against the fixed fixture set (v5, v9, v11 and v12)
  was rejected. The newest, v12, fixed the formatting faults and handled long documents, but
  still dropped directives from four of the five test artifacts. Only v4 is recorded as
  validated, and only after its output was repaired by hand; its record says so. This release
  ships v11. Work on a validated contract continues in 0.9.1.

  **Still works:** compiling a sidecar for a new or edited artifact, and `gov compile`. Neither
  depends on this. **Does not work:** re-extracting an existing corpus through a changed
  contract. If you need that, stay on the contract your corpus was extracted with until a
  validated one ships.

  Do not work around this with `--skip-fixture-proof`. That flag exists for the validation run
  itself. Using it here re-extracts your corpus through a contract that was tested and rejected.

- **`spec-plan-coverage`**: 160 requirements across SPEC-008, SPEC-009, SPEC-011 and SPEC-025
  are not yet covered by any acceptance criterion in their plans, and two plans point at a spec
  file that does not resolve. This release only backfilled SPEC-023 and SPEC-024 (76 criteria,
  27 requirements). The check is correct; the remaining backfill is still to do. No effect on
  your projects.

- **`release-plan-set-complete`**: fails while any phase planned for this release is still
  open. The only open one is the phase that closes the release, so this clears when the release
  is done. No effect on your projects.

- **`corpus-gates`**: three findings in edikt's own governance. The anchor check still counts
  unmeasured anchor drift as a failure: `gov compile --check` now prints the real stale count
  instead of a hardcoded `0`, but the check has not been switched to read it. Three proposed
  ADRs have no sidecar and are counted as unmeasured rather than skipped. Two directives
  contain unresolved bare ordinals. No effect on your projects.

- **`corpus-coverage`**: ADR-054 was superseded by ADR-085 after the coverage baseline was
  taken, and the check has no way to accept an artifact leaving the corpus legitimately. One
  behavioral verify in edikt's own governance is still waiting for human approval, and the
  check counts it on purpose. No effect on your projects.

- **`check-anchor-provenance`**: ADR-086's five directives and prohibitions state obligations
  that their recorded source quotes do not contain. Known and not fixed in 0.9.0. Affects
  edikt's own governance only.

- **`consumer-migration`**: two issues you may see. `doctor` reports one accepted artifact
  with no sidecar when that artifact carries the `edikt:migration:skip` marker, because one of
  doctor's checks honours the marker and another does not. And `delivery-map.yaml`'s header
  still refers to a "ROUTING TABLE" that no longer exists.

- **`globmatch-python-parity`**: fails only on a machine that once ran edikt's Python
  integration tests, because a leftover `test/integration/.venv/` gets scanned. Not a product
  defect.

- **`integration`**: 21 end-to-end tests fail inside edikt's full test run and pass when run on
  their own. The test runner isolates `CLAUDE_CONFIG_DIR` so no test can touch a real Claude
  profile (INV-007), which leaves these tests with no credentials. Pointing them at a real
  profile would break that isolation, so the fix is to give them their own isolated,
  logged-in profile, planned for 0.9.1. Not a product defect.

## v0.8.0 (2026-08-24)

edikt's hook tier no longer needs `python3`. Every lifecycle hook used to shell out to it to emit
protocol JSON; on a machine without `python3` — increasingly common on macOS — a hook
would silently no-op while `doctor` kept reporting healthy. All 22 hooks are now
ten-line shims that exec the Go binary directly, and each migration is verified against
a recorded characterization corpus so the replacement reproduces the original bash
hook's exit code, stdout, stderr, and filesystem effect byte-for-byte.

### Changed

- **Plan phases can be owner-gated, and can carry metadata the schema did not anticipate.**
  `plan-criteria.v1` had three classifications — testable, operational, informational — and
  refused every key it did not know. A phase whose completion is a human decision (a ruling, a
  sign-off, a go/no-go) had no shape: the only ways to make the plan loadable were deleting the
  owner's gate text or labelling the phase as something it is not. A consumer left the plan
  unverifiable instead, so `edikt verify` covered nine of their ten plans and nothing reported
  the tenth. Two additions: `classification: owner`, whose criteria are never executed and are
  recorded as `skipped: owner-gated`; and `phase_metadata`, a freeform object the runner
  ignores, so the next unanticipated concept has somewhere to go.

  `owner` is deliberately not a synonym for `informational` — informational means there is
  nothing to check, owner means a person must act and may not have, and a report scanned for
  outstanding human work needs to tell them apart.
- **`edikt verify PLAN-NNN` now resolves a plan by its id.** Sidecars on disk are
  `PLAN-NNN-<slug>-criteria.yaml` while every doc and habit says `verify PLAN-NNN`, and
  matching was exact-stem only — so the id everyone types never resolved. It now prefix-matches,
  anchored on the hyphen so `PLAN-02` cannot resolve `PLAN-027`. An id matching more than one
  plan is refused with the candidates named rather than resolved by picking one: a confident
  answer about a plan you did not name is worse than the miss it replaces. A genuinely missing
  sidecar still exits 2 with the path it looked for, unchanged.
- **`verify_kind` is now emitted bare, never quoted.** The extractor produced both
  `verify_kind: behavioral` and `verify_kind: "behavioral"` across a corpus, so
  `grep 'verify_kind: behavioral'` undercounted — reported by a consumer counting how many
  fixtures a regeneration had just obliged them to write. YAML treats the two as the same
  string; nothing downstream changes. Existing sidecars carrying the quoted form are still
  counted correctly by edikt's own tooling.
- **`gov compile` no longer dispatches the extractor itself — it emits a plan.** When artifacts need
  extraction, Phase A now writes a schema-valid dispatch plan and stops; `/edikt:gov:compile` fans
  out one `sidecar-extractor` per item and then calls `edikt phasea verify` to check the results
  against the plan. Three new verbs support that flow (`phasea plan`, `phasea verify`,
  `phasea restore`), each item is verified independently with a named cause when it fails, and a
  failing item is re-dispatched under a bounded attempt budget instead of failing the whole compile.
  The in-binary LLM dispatcher is deleted outright, so the rule that tier-2 never invokes an LLM now
  holds with zero exemptions rather than a documented carve-out.
- **All 22 hooks now ship as Go-backed exec shims**, removing the `python3` dependency
  from the hook tier entirely.

### Added

- **Per-directive `paths` and `enforcement` on sidecars (schema v2.1).** A single directive or
  prohibition can now narrow itself to its own globs instead of inheriting the sidecar's, and can
  escalate or de-escalate itself with `enforcement: deny` / `enforcement: advisory`. Both fields
  are optional and additive — `schema_version` is unchanged at 2, and a sidecar using neither
  compiles byte-identical to before. Useful when one artifact governs several areas and only some
  of its rules should block a write.
- **Write-time grade is derived from what a rule is, not asserted by hand.** Invariants and ADR
  prohibitions default to `must`; everything else defaults to `advisory`. A per-directive
  `enforcement` value always wins over that default. No re-extraction is needed — every input
  already exists in every sidecar.
- **Narrowed directives now also reach you before the edit, not only at it.** A directive scoped by
  its own `paths` renders a compact digest (text and id) into its topic file's ambient body, on top
  of full `directive-index.yaml` delivery. Directives relying only on sidecar-level `paths` are
  unchanged and stay index-only. A hard token-budget test keeps the ambient surface far below its
  pre-existing baseline.
- **An injection-volume regression gate.** `test/test-injection-budget.sh` measures the compiled
  directive index against a pinned baseline and names the specific globs that grew. It runs inside
  `gov compile` as a non-blocking report alongside the existing fail-closed verify, so a change that
  quietly doubles what gets injected on every write is visible in the run that caused it. The
  detector is itself proven by positive and negative fixtures rather than assumed to work.
- **`test/test-hook-corpus-replay.sh`** — replays the committed hook corpus for every
  migrated hook and fails on any behavioural difference, so byte-parity with the
  original bash hooks is checked automatically instead of only by hand.

### Security

- **The INV-005 sentinel guard did not enforce under a common condition (v0.7.0-rc1 →
  v0.7.3).** `pre-tool-use.sh` emitted two top-level JSON objects in one invocation — the
  guard's decision, then a project-context advisory. Claude Code parses hook stdout by its
  first character and treats invalid JSON as plain text; two concatenated objects are invalid
  JSON, so the host discarded everything, `permissionDecision: deny` included. All four deny
  branches were inert: an agent could edit compiled governance surfaces,
  `.claude/settings.json`, or a managed sentinel region unimpeded.

  **Trigger:** `.edikt/config.yaml` present **and** `docs/project-context.md` absent. A fully
  initialised project emits one object and is unaffected.

  **Workaround without upgrading:** run `/edikt:init` so `docs/project-context.md` exists; the
  advisory stops firing and the decision reaches the host. Check with
  `test -f docs/project-context.md`.

  Fixed by folding the advisory into the guard's own reply, so the hook always emits exactly
  one JSON object. A new gate, `test/check-hook-stdout-single-object.sh`, asserts that for
  every recorded hook stdout across all 22 hooks.

  A fuller advisory covering the affected v0.7.x releases is held privately and is not
  published with this release. Everything needed to determine whether you were affected — the
  trigger condition, the check, and the workaround — is stated above.

### Fixed

- **`edikt next-id` handed out ids that were already taken.** It read a single directory and
  printed the result as though it described the whole project, so an id held in another
  checkout — a worktree, with its sidecar already written — was offered as the next free one.
  Minting a taken id corrupts quietly and surfaces at merge. It is also worse than a filename
  clash: an id is a relationship anchor, and in the reported case the occupant was live, dated,
  and already held the exact role the new record claimed to be establishing, so committing
  would have produced structural drift rather than a rename conflict.

  `next-id` now collects ids from every checkout `git worktree list` reports, including
  worktrees outside the repository directory. It prints what it scanned on every run
  (`Scanned: 3 checkouts …`), and when it cannot enumerate them — no git, not a repository,
  the command failed — it says the scan covered this working tree only and names why. It never
  degrades silently into the same authoritative-looking line, which was the actual defect.
- **`edikt doctor` reports two artifacts holding the same id.** Refusing to mint a collision
  only helps at allocation time; ids also collide through merges, manual copies, bad renames,
  and branches nobody ran `next-id` on. The check names **both** paths, because which one is
  the intruder is not something edikt can know, and reports its denominator on a clean run.
- **A regeneration could add fixture obligations without saying so.** A `sidecar-extractor`
  run may introduce directives with `verify_kind: behavioral`, and each one requires a
  positive AND negative fixture script before `gov compile` will render. A consumer project
  went from 0 to 10 behavioral verifies across three artifacts in a single regeneration, none
  with fixtures, and the next compile refused — the fix they were shipping was blocked by its
  own sidecar. `edikt phasea verify` now reports the debt by artifact, with a total, at the
  one moment it is known and not yet blocking. `doctor`'s Verify Kind Coverage tally is
  post-hoc and does not say a fixture will be *required*.
- **Rejecting a proposed topic description did not stick.** Rejection removed the pending file
  and recorded nothing, so the next extraction re-proposed the same description: `reject →
  compile → re-proposed`, with no exit. The only escape a consumer found was approving a
  description for a topic they had already decided was dead. The decision now persists in
  `.edikt/topic-rejections.yaml` — committed, beside `topics.yaml`, because it is the team's
  decision and `.edikt/state/` is gitignored — and a rejected topic is neither re-proposed nor
  given an empty slot. Because rejecting a description usually means the *topic* should not
  exist, the rejection also names every sidecar still declaring it, and compile reports such
  topics as rendering without a description by decision rather than by oversight. Delete an
  entry to undo.
- **`suppressed_directives[]` was documented as if regeneration might clear it.** The schema
  says both `manual_directives[]` and `suppressed_directives[]` are never overwritten by the
  extractor, but the compile summary gave the preservation clause only to `manual_directives`.
  Reading the prose rather than the schema, a consumer concluded a no-argument
  `adr:compile` would wipe an artifact's 12 suppressions and re-publish directives for a
  frozen subsystem — wrote it up as a governance finding and imposed a workflow constraint on
  themselves before withdrawing it. A doc omission became a false defect. Both docs now carry
  the clause.
- **Two enforced limits were documented nowhere.** The behavioral-fixture requirement pointed
  at "Plan C", internal shorthand that resolves to nothing outside this repo — the error now
  links [the fixture guide](https://edikt.dev/governance/behavioral-fixtures), which is new and
  documents the convention, including that the compile validates the fixture *path* and not the
  filename, so several directives may share one pair. And the 160-character cap on a topic
  description, previously discoverable only by hitting it, is documented with its reason: every
  description loads into the ambient topic index on every edit, and 160 characters is roughly
  the 25-token per-topic budget that index is priced at.
- **`migrate sidecars` destroyed directive blocks it could not parse (v0.7.0-rc1 → v0.7.3).**
  Phase A strips the in-body `[edikt:directives:start]` block from an artifact once its sidecar
  is written. For blocks it could parse, the contents were preserved first. For blocks it could
  not, nothing was preserved: the sidecar recorded `schema_detected: unknown` and no content,
  the block was removed from the `.md`, and the command exited 0 reporting
  `N sidecars wrote, 0 failed`. The directive text then existed nowhere on disk.

  **Trigger:** a sentinel block whose inner YAML carries none of `content_hash`,
  `topic` + `directives`, `source_hash`, or `directives`. Every shape edikt itself writes
  carries one of those and is unaffected — hand-edited blocks are the realistic casualty.

  **Am I affected:** run `edikt doctor`, which now names affected artifacts under
  **Migration Content Loss**. A preservation block holding `schema_detected` and nothing else is
  the signature, and it is precise: from this release an unparseable block is preserved under
  `raw_body`, so that state can only have been produced by an affected build.

  **This is not fully recoverable.** Recover the affected `.md` from version control and re-run
  the migration. `migrate sidecars` writes no backup — earlier versions of this tool and its
  docs claimed a pre-migration copy was kept under `.edikt/backups/`, which was never true for
  this command; both are corrected here.

  Fixed by preserving an unrecognised block verbatim under `migration_preserved.raw_body`,
  which the extractor reads as source prose. A control across all five sentinel shapes asserts
  the block's text survives into the sidecar.

  A fuller advisory is held privately and is not published with this release. Everything
  needed to determine whether you were affected is stated above, and the recovery steps are in
  the [sidecar migration guide](https://edikt.dev/guides/sidecar-migration#recovering-a-block-lost-by-an-earlier-build).
- **The post-extraction lossless check passed artifacts it never examined.** It compared the
  extractor's output against the preserved directive list, and when that list was empty it
  compared against nothing, found nothing missing, and reported a clean result. Artifacts it
  cannot compare are now reported as UNMEASURED and named, and follow the same `--on-loss`
  policy as a real loss — proceeding without verification is a decision, not a default.
- **Stale JSON schema copies under a project's `.edikt/schemas/`.** These are installed once
  by the compile commands and never refreshed, so a project that first compiled before a
  schema gained fields kept the older copy indefinitely. The binary is unaffected — it
  validates against a schema compiled into it — but the copy is what the extractor resolves
  first and what your editor validates against, so the symptoms are extraction drift and
  spurious editor errors on valid files. edikt's own copies are refreshed and every mirrored
  schema is now checked for drift on each test run. To refresh a project's copies:
  `cp ~/.edikt/current/templates/schemas/*.schema.json .edikt/schemas/`.
- Corpus scenarios that named a disable-flag branch but recorded output byte-identical
  to their own baseline, so deleting the guard left them green. Each is now proven by a
  test that fails when the guard is removed.
- Two read-only reviewer agents declared `allowed-tools:` (the slash-command key)
  instead of `tools:`, which agents ignore — both ran with full write access.

## v0.7.3 (2026-08-20)

A second, unrelated field report from `dcsg/bok-services` — not the upgrade-path report
v0.7.2 already closed, but a full W0 governance transition (50 sidecars, schema 2→3
recompile) run on v0.7.1. Four findings (N1–N4), triaged against source rather than the
report's own diagnosis; see
`docs/internal/audits/TRIAGE-2026-08-20-bok-services-governance-projection.md` for the
full classification.

### Fixed

- **`gov compile --check` misses an orphaned, unmanifested compiled surface (N1).** The
  bidirectional filesystem-vs-manifest reconciliation the report asked for already
  existed and was correctly designed — it has its own passing unit test for exactly this
  scenario. The real defect was narrower: the real call site
  (`internal/govrun/twophase.go`) constructed its `Options{}` without setting
  `OutDir`/`IndexPath`, so the orphan-detection half of the check silently read an empty
  path and found nothing, while missing/content-drift detection on manifested surfaces
  kept working. `CheckRenderFreshness` now applies the same defaulting `Merge()` already
  applies to its own copy of the same fields. A codebase-wide sweep for the same bug
  class (a struct field with a documented default only some consumers apply) found this
  is the only live instance.
- **`doctor`'s `MISSING` check has no way to express "deliberately not yet projected" (N2).**
  A `status: proposed` artifact with no explicit opt-out unconditionally hard-fails, and a
  project excluding several proposed records by design gets permanent, unfixable errors —
  plausibly why N1 went unnoticed, since a doctor run that can never reach zero trains
  users to stop reading it. Scoping `MISSING` to `status: accepted`/`status: active` (the
  report's own suggestion) would have been wrong — this repo's own `ADR-063` is `proposed`
  with a legitimate, real sidecar. Added an explicit, per-artifact opt-out instead:
  `sidecar: skip` frontmatter (optional `reason:`) or a
  `<!-- edikt:sidecar:skip reason="…" -->` body marker, wired into the same skip-list gate
  the existing `migration: skip` markers already use.
- **`gov compile` warns when `no-directives:` is set but directives are still compiling (N3).**
  `no-directives:` is a warning suppressor, not an instruction — it has never affected
  which directives compile, only whether an empty-ruleset warning fires. A field report
  documented an operator misreading the name, applying it to an artefact whose 12
  directives an owner ruling meant to stop, seeing no error, and shipping a false
  suppression claim. A new check in `commands/gov/compile.md`'s orphan-detection pass (and,
  for defense-in-depth, the deprecated `--legacy` compile path) now warns the moment the
  key is applied to an artefact with a non-empty effective rule set — additive, no
  breaking change, independent of whether the key is ever renamed.
- **`gov schema-check`'s fixture exclusion is broadened and documented (N4).** The
  report's suggested "reserved directory name" mechanism already existed — schema-check
  already skipped any directory named exactly `fixtures` — just narrower and
  undocumented enough that a project using its own convention (`sidecar-fixtures/`,
  `test-fixtures/`) never found it. Broadened to match any directory basename containing
  `fixture`, and documented in the command's help text.

### Proposed, not decided

- **ADR-069 — rename the `no-directives:` frontmatter key to `empty-directives-reason:`.**
  Status: proposed, not accepted. The key's *name* invites the exact misreading N3
  documents, but it is a governance-corpus-facing frontmatter contract every downstream
  project's `.md` files can carry — a rename is proposed with a deprecation path (both
  keys recognized, old one warns) rather than shipped as a direct edit, matching this
  project's own convention for frontmatter/schema contract changes.

### Filed, not fixed

- **Three doctor checks share N1's exact bug shape.** A codebase-wide sweep beyond N1's
  own root cause found `doctor_orphan_surfaces.go`, `doctor_topic_scope.go`, and
  `doctor_topic_descriptions.go` all silently swallow `os.ReadDir` errors on the
  governance directory the same way — any error, not just "doesn't exist yet," silently
  drops the check from doctor's summary, risking a false "result: healthy." Filed
  (`docs/internal/issues/doctor-orphan-topic-scope-descriptions-swallow-readdir-errors.md`)
  rather than fixed here: `0.8.0-rc1` has active, in-progress tooling for exactly this
  cross-cutting audit, and an independent fix here risked duplicating or conflicting with
  that effort.

## v0.7.2 (2026-08-19)

A defect sweep sourced from the 2026-08-19 strategic review (§5, D1–D14) and
the BRAIN-006..009 verification passes (N1–N6), plus a handful of post-flight
naming/schema bugs and a brainstorm allocator collision found while verifying
those brainstorms. Bug fixes only — D3 (the one architectural item in the
review) is deferred; see below. A second sweep, sourced from a real
downstream upgrade field report, follows in its own **Fixed** section below.

### Fixed

- **Path resolution.** `docs:intake`, `doctor`, `session`, and `code-review`
  hardcoded `{base}/decisions`, `{base}/invariants`, `docs/plans`, and similar
  paths instead of honoring the configured `paths.*` keys, so imported ADRs
  and invariants could be invisible to compile, doctor under-counted
  decisions/invariants/plans against a project's real layout, and the drift
  command's spec pick was alphabetical rather than recency-ordered
  (`ls | head -1` vs `ls -t | head -1`). All four commands now resolve
  `paths.decisions`, `paths.invariants`, `paths.plans`, and `paths.specs`
  explicitly. `doctor` also drops its stale `/edikt:intake` suggestion in
  favor of the real `/edikt:docs:intake` name, and `intake.md`'s section
  numbering no longer skips a section.
- **Init fixes.** `/edikt:init` never ran `/edikt:gov:compile` after
  generating governance, so a fresh init ended in the exact "compile pending"
  state `doctor` immediately flags — init's §4b now runs a conditional
  compile whenever sidecars exist. Init's config template omitted the
  `brainstorms` path key that `config.md` documents, so it's now written by
  default. The five generated README stubs (and the brownfield guide's
  manual-capture walkthrough) taught dead command names
  (`/edikt:adr`, `/edikt:invariant`, `/edikt:plan`, …) instead of the real
  `:new`/`sdlc:` forms — both now print commands that actually run. The
  guideline sidecar-extraction glob matched `README.md`/`index.md` alongside
  real guidelines, dispatching the extractor at non-guideline files; it now
  skips them.
- **Dead `/edikt:team` route removed.** `templates/CLAUDE.md.tmpl` and the
  live `CLAUDE.md` both routed "team onboard" to `/edikt:team`, a command
  file that has never existed — not deprecated, just dead. The trigger row
  now points at `/edikt:init` directly, and the three tests that pinned the
  old row (`test-v031-team-consolidation.sh` and two upgrade
  3-way-merge/safe-replace pytest cases) were updated to the new literal.
- **Brainstorm ID allocation.** `/edikt:brainstorm` allocated the next
  `BRAIN-NNN` id by counting existing files rather than taking the max
  in-use number, so a gap or an out-of-order deletion could mint a
  colliding id. Allocation now goes through a new `bin/edikt next-id brain`
  (max-based, aware of both file-form `BRAIN-NNN-slug.md` and directory-form
  `BRAIN-NNN-slug/` entries), with a max-based prose fallback when the
  binary is unavailable.
- **Spec AC-form consistency.** `spec.md`'s prose acceptance-criteria
  template showed `AC-001` while its own YAML sidecar example used
  `AC-001-1`, an internal contradiction. The prose template now matches the
  sidecar: pass-through PRD criteria keep `AC-{FR}-{seq}` verbatim, and
  criteria the spec itself adds use `SAC-NNN`.
- **Post-flight L1 contract.** `post-flight.md` expected lowercase
  `plan-<slug>` L1 verdict filenames while `bin/edikt verify` actually
  writes `PLAN-` case — a mismatch that only happened to work on
  case-insensitive filesystems and would silently fail to find L1 verdicts
  on Linux CI. It now sources the single naming definition in
  `templates/hooks/_plan-naming.sh` and tries both known forms. The L1
  schema reference was pointing at the wrong artifact; it now validates
  against `templates/schemas/verify-report.v1.schema.json`, a new schema
  artifact that pins the actual shape `bin/edikt verify` writes. The
  HEAD~1..HEAD diff fallback used to degrade silently; it now surfaces a
  `diff_fallback` field and a visible warning in the command's output.
- **Docs truth fixes.** The v0.6.0 CHANGELOG entry claimed an "init style
  detection" feature that was never actually implemented in `init.md`; the
  claim is removed with a dated correction note. `website/guides/brownfield.md`
  advertised audit output edikt doesn't produce and used the same dead
  command names as the README stubs above; both are corrected.
  `docs/internal/assumptions.md` was titled "Harness Assumptions" but
  contains only model assumptions — retitled with a note distinguishing it
  from `docs/architecture/assumptions.md`. The Claude Code parity doc's
  `SubagentStart` row was marked unshipped even though it's registered in
  `settings.json.tmpl`; corrected to shipped.

### Fixed (second sweep — real downstream `dev`→0.7.1 upgrade field report)

Nine defects found on an actual `dcsg/bok-services` upgrade run (24 ADRs, 15
invariants, 39 sidecars), triaged and fixed against this repo's own source
rather than the report's own diagnosis — three of its twelve findings turned
out to already be handled or to name a command that already shipped; see
`docs/internal/audits/TRIAGE-2026-08-20-bok-services-071.md` for the full
classification.

- **`migrate to-v2` no longer credits an unvalidated pass as "already v2."**
  `WouldConvertToV2`/`ConvertFileToV2` only ever detected the ABSENCE of v1
  markers, never the PRESENCE of what v2 requires — a hand-authored metadata
  card carrying neither reached the "already v2" bucket unvalidated, exactly
  how two malformed sidecars on the field-report corpus passed `migrate to-v2
  --dry-run` as current while `doctor` correctly flagged them SCHEMA INVALID
  on the same run. Reuses `sidecar.Discover`'s own `Load()` result — the same
  call doctor's check makes — so a file that fails to load now lands in a
  new `invalid` bucket instead.
- **`/edikt:upgrade` merges hooks by basename, not by whole-type presence.**
  A project with `PreToolUse`/`PostToolUse` already registered (true for
  nearly every pre-0.7.1 install) got nothing added when the template's
  script list under those types grew — `verify-gate.sh` and both
  `inject-directives-{pre,post}.sh` silently never installed, and `doctor`'s
  own remedy ("Run `/edikt:upgrade` to install it") would not have worked,
  since upgrade never diffed below the type level. The merge is now a
  two-pass, basename-level algorithm: add any template command missing from
  an existing type, then separately retire a hook only when it's edikt-owned,
  no longer shipped anywhere, and its file no longer exists on disk (closing
  a related gap where `pre-compact.sh`, retired since v0.5.0/ADR-014, stayed
  registered into a permanent, non-self-healing `doctor` ERROR).
- **§2c's legacy agent classifier's diff feed, not its v0.4.3 rule, was
  wrong.** Three defects around the pre-v0.6.0 fallback path, the
  classification rule itself unchanged: the prescribed `diff -u` had its
  `+`/`-` backwards relative to the very next line of prose; the classifier
  diffed the raw template against a stack-FILTERED install, producing a
  constant spurious USER DIVERGENCE for every stack-gated agent
  (`backend.md`, `frontend.md`, `qa.md`); and it had no way to tell "this
  installed file matches an older, unedited template version" from "this is
  a real edit" — both looked like the same raw deletions. Fixed the diff
  direction, materialize a stack-filtered template before comparing (the
  same `apply_stack_filter` the provenance-first path's own Step 5 already
  runs), and check retained prior template versions before finalizing
  USER DIVERGENCE.
- **`doctor` resolves `$CLAUDE_PROJECT_DIR` hook commands instead of
  mis-extracting them.** The hook-path checker's command extractor was a
  regex, escape-blind by construction — a hook quoted as
  `"$CLAUDE_PROJECT_DIR"/.claude/hooks/foo.sh` (reproducible live against
  this repo's own `tools/edikt/.claude/settings.json`) degraded to a lone
  captured backslash, reported as a false ERROR on a legitimate, existing
  hook. Replaced the regex with the JSON decode doctor's own basename checks
  already use, which resolves escapes correctly by construction, and added
  `$CLAUDE_PROJECT_DIR`/`${CLAUDE_PROJECT_DIR}` expansion alongside the
  existing `$HOME` handling.
- **`gov reextract --status` degrades instead of hard-failing when the
  sidecar-extractor agent isn't project-local.** The resolver
  (`internal/phasea/agentmodel.go`) was project-local-only with no fallback;
  `Status()` treated that as fatal even though the identical resolution
  failure is already non-fatal on the real dispatch path. It now falls back
  to the active Claude profile's `agents/` directory — the same location
  `doctor`'s own agent-drift check already covers, via a newly-shared
  `internal/claudepaths` resolver — and `Status()` degrades `PromptVersion`
  to `UNKNOWN` rather than failing the whole report. Closes the case where
  `/edikt:upgrade` §7's own "if the status check fails, say nothing further"
  contract turned a perfectly resolvable agent into silent, invisible
  skipping of the re-extraction offer.
- **`edikt install` reports when it did not activate the version it
  staged.** Install and `use` are deliberately separate verbs, but install's
  success path printed nothing about that split — `edikt version` correctly
  kept reporting the prior tag, with no explanation, easy to mistake for the
  install having failed. Install now prints `installed <tag> (not activated
  — run \`edikt use <tag>\` to activate)` unless the installed tag is
  already active.

### Deferred

- **D3 — `runner.go`'s `claude -p` shellout (ADR-030/INV-012 tension).** The
  owner ruling on this sweep was "whatever is better and more reliable for
  userland, no regressions," which resolves to deferring the rewrite rather
  than rushing it into this patch. The exempt-file entry for
  `tools/edikt/internal/phasea/runner.go` is re-anchored: the removal
  deadline moves to v0.8.0, pending the Phase A re-orchestration decision
  tracked in BRAIN-009 Q8 (pure tier-1 Task dispatch vs. a host-dispatch
  abstraction that still shells out). The rewrite gets its own cycle.

## v0.7.1 (2026-08-17)

Patch release fixing real defects found by an end-to-end install smoke test
run against the published v0.7.0 release assets (curl and brew paths).

### Fixed

- **`install.sh` left a stray tarball behind after every successful
  install.** `stage_launcher()` downloaded the launcher release tarball
  directly into `.edikt/bin/` instead of a temp staging directory, and never
  cleaned it up on the success path — reproducible on 2 of 2 clean installs.
  Now stages in a dedicated `mktemp -d` directory and removes it on every
  exit path, success included.
- **A genuine `SIGTERM` or Ctrl-C during install could bypass cleanup.** The
  fix above only ran on the script's own normal control flow; an external
  interrupt mid-download skipped it entirely. A `TERM`/`INT`-scoped signal
  trap now guarantees the staging directory is removed even on a real
  interrupt, without the downsides of a blanket `trap ... EXIT`.
- **A checksum-mismatch install printed a confusing second error.**
  `install_launcher()` was silently reporting success even when the launcher
  install actually failed (a `return $?` was reading an unrelated cleanup
  command's exit code instead of the real one), causing a generic "No such
  file or directory" crash to follow the real, already-printed error.
- **`edikt upgrade`'s "what's new" summary couldn't find `CHANGELOG.md`.**
  The release workflow's payload tarball never packaged it, even though the
  upgrade command already expected to read it from `~/.edikt/CHANGELOG.md`.

### Known limitation (unchanged from v0.7.0, now documented)

- Direct `Edit`/`Write` to `settings.json` is still denied by design — the
  JSON-region managed-hash verifier isn't built yet. `commands/upgrade.md`
  now documents the sanctioned workaround (merge via `Bash`, not
  `Edit`/`Write`). Tracked for a future version:
  `docs/internal/issues/settings-json-managed-region-verifier-unimplemented.md`.

## v0.7.0 (2026-08-14)

> **MIGRATION REQUIRED**
>
> v0.7.0 raises the version-line floor from 0.6 to 0.7 (`versionLineFloor`, gov-sidecar
> schema v2 → v3 compile output). This is a **directional** gate: it can stop a new v0.7
> binary from operating on a corpus older than it expects, but it cannot make an
> already-shipped v0.6 binary refuse a v2/v3 corpus cleanly. Upgrade the `edikt` binary
> itself before running any governance command against a project that has already been
> touched by v0.7.0 tooling. If your sidecars are still on schema v1, run
> `edikt migrate to-v2` before your next `gov compile` — a v1 sidecar left in place will
> cause the compile pipeline to refuse to dispatch at all once any v2 sidecar exists
> alongside it.

Fixes from the first full-SDLC field run of v0.6.0 (RCP v0.1, 2026-08-02), plus a rewrite of
write-time enforcement itself. **Read the next section even if you skip everything else** —
it changes what happens the moment you save a file, not just what a command prints.

### Write-time enforcement now actually enforces — expect real new denials

Three changes land together and compound each other. None of them are new bugs; they are
the deny channel finally doing what it was always supposed to do, plus a corpus that was
undercounting how much of it applies.

- **BREAKING: the deny channel now actually denies (ADR-061).** Previously, `{"continue":
  false}` was a post-hoc turn-kill: the write landed on disk *first*, and only afterward did
  the turn terminate. Measured directly against production transcripts: **14 of 14** denied
  writes had already gone through. This release fixes the shape so a MUST-grade write is
  refused *before* it happens. This is the single most surprising behavior change in this
  release: edits that used to silently succeed (with the turn dying strangely afterward) will
  now be flatly rejected, with a reason. If a workflow depended on "the turn stops, but my
  edit is still there," that workflow now needs to read the deny message and revise instead.
- **Directive grading corrected — the corpus was undercounting what's MUST-grade (ADR-064).**
  Grade derivation previously only recognized `MUST NOT` / `NEVER` / `NO EXCEPTIONS` as
  must-grade signals; a bare positive `MUST` / `SHALL` / `REQUIRED` fell through to
  `advisory`. Measured: **404 of 420 (96%)** directives graded `advisory` actually carried
  obligation strong enough to be `must`. Grade is now derived from full RFC-2119 modal force.
  **Combined effect with the fix above:** your corpus's *content* has not changed, but the
  volume of directives that can now genuinely deny a write roughly doubled at the same moment
  the deny channel started actually firing. Expect noticeably more write-time blocking after
  upgrading than you saw on v0.6.0, on the exact same project — this is the corpus finally
  being enforced as written, not new restrictions being added.
- **New mechanism: the write-time injection tier (ADR-060).** Enforcement no longer depends
  on whether a governing rule happened to already be loaded in context. A `PreToolUse` hook
  now runs `hook match` against the file actually being written, independent of ambient
  recall, and denies or annotates based on what that specific file's own directives say. This
  is what makes the two fixes above meaningful in practice, not just in theory.

### Schema

- **`gov-sidecar` schema v2 → compile output v3 (ADR-059).** The old keyword-routing table
  (629 terms) is replaced by a one-line topic index; `directive-index.yaml`, `manifest.yaml`,
  and per-topic `SKILL.md` packages are new or changed rendered surfaces; `compiled_at` is
  removed from compiled output entirely (for byte-for-byte determinism). Running
  `gov compile` or `doctor` after upgrading will show a differently-shaped output tree — this
  is expected, not an error.

### Security

- **F-042: a real integrity-verification gap in `edikt upgrade` is closed.** The upgrade path
  (distinct from `install.sh`, which was already correct) checked payload integrity against
  an unsigned, never-published `<url>.sha256` sidecar file. When that predictably 404'd, the
  fallback path recommended `EDIKT_INSTALL_INSECURE=1` — which also silently downgraded a
  cosign verification that had genuinely **failed** into a mere warning. Fixed: `SHA256SUMS`
  is cosign-verified first, and the payload digest is read only from that already-verified
  document. If you use `edikt upgrade` rather than re-running `install.sh`, this closes a real
  hole in what that command was supposed to already guarantee.
- **F-071: `Bash(git :*)` removed from the default permission allowlist.** The prior pattern
  let command-chaining (`git status && anything-else`, `git status; anything-else`) execute
  the *entire* chained line unprompted — the allowlist covered the first command and silently
  ran whatever followed it too. Every `git` invocation now prompts once, the same as any other
  command not on the allowlist. **You will see new permission prompts on git commands that
  previously ran silently — this is the fix working as intended, not a regression.**

### Everything else from the v0.6.0 field run

- **python3 is an undeclared runtime dependency of the hook tier (ADR-058) — recorded, NOT fixed here.** `docs/project-context.md` states "no runtime dependencies — installation is copy .md files only" and "shell scripts for hooks, bash, no external dependencies". Measured: **19 of 22 shipped hook templates invoke `python3` at runtime** (not 10 as first reported) — `phase-end-detector.sh` 23 times, `subagent-stop.sh` 14, `stop-hook.sh` 9, `verify-gate.sh` 7 — for JSON building, SHA-256, and timestamp math. It is undeclared and unchecked: `install.sh` uses python3 itself but never verifies it for the hooks it installs, and `doctor` does not probe for it. Invisible on macOS, silently inert on a minimal Linux image — the `stat -f` (D23) portability class. The irony is in the record: INV-003 requires serializer-built JSON, bash has no serializer, so python3 became the de facto one; the invariant is right and must not be weakened, and what changed is that a second implementation now exists. Remedy assessed: SPEC-011's own thin-shim + `edikt hook match` pattern generalises to retire it at near-zero marginal cost, since the Go binary is already a hard dependency of the heaviest python3 users. Recommendation — fold the PATTERN into the stage-2 hook work (which is already building shim+verb, permit rows, and the fail-open contract) and schedule the 19-file migration as its own tracked follow-up; fail-open must not regress into fail-closed when a verb is absent. Awaiting owner ruling.
- **Anchor verification (ADR-056) runs once, at extraction time, and never again — recorded, NOT fixed here.** ADR-056 (above, this changelog) added a third acceptance rung to Phase A: every anchor of every directive and prohibition must quote its parent `.md` byte-exactly at the recorded line range, or the dispatch fails and rolls back. Measured directly from a 2026-08-16 sidecar-mutation run (GL-002 Part III, `logs/sidecar-mutation-harness-20260816.log`): `sidecar.VerifyAnchors` has exactly one production call site in the entire codebase, inside that same Phase A acceptance gate. Nothing calls it again after a sidecar is accepted. `gov compile --check`'s own "anchor drift: N stale" line cannot report anything but zero — the zero is a literal in the format string, not a computed value. For a sidecar with no `paths:` — which is where the hard, ambient-core MUST invariants live — a dropped or corrupted anchor is invisible everywhere afterward: confirmed with a full, non-`--check` `gov compile`, whose rendered output was byte-identical before and after the mutation. This is not a claim that today's anchors are wrong; the corpus was verified once, at write time, and nothing recorded has silently corrupted one since. It means the release's claim to falsifiable, continuously-checked governance is narrower than it reads — "anchors are verified" holds at the moment of writing and is unmeasured forever after. Remedy assessed: wire `sidecar.VerifyAnchors` into `gov compile`'s standing run (every compile, not only Phase A's one-time acceptance gate), prioritizing `paths:`-less sidecars first, since `paths:`-declaring sidecars currently get partial, accidental coverage from an unrelated per-topic-file staleness fingerprint that `paths:`-less ones never touch. Awaiting owner ruling.
- **Topic descriptions are proposed once per topic, not left blank (ADR-057).** SPEC-011 ruling 1 specifies the topic registry is populated *extracted-then-approved*; phase 1 shipped *blank-then-owner-authored* — one pending slot per topic with `description: ""` and nothing proposing anything. Survivable in this repo (the owner authored all ten); a defect for an adopting project, which would install edikt, compile, and receive a dozen empty slots — and since the topic index REPLACED the 629-term routing table, an owner who leaves them empty has no routing tier at all. The constraint that caused it is real: a topic spans up to fifteen artifacts while extraction is per-artifact isolated (ADR-027), so no extractor dispatch ever sees a topic whole. Resolved as a ONE-SHOT PER-TOPIC PROPOSAL DISPATCH at seeding time, reading that topic's compiled directives across artifacts and writing a draft line plus evidence into the pending slot for the human to edit and approve — corpus-level judgment made once and pinned, never re-derived per compile (the paths-inference shape). Explicitly NOT per-artifact extractors each proposing with compile picking a winner: choosing inside compile is per-compile judgment, the v0.4.5 failure mode, and GL-003 forbids chaining the pass into compile's dispatch loop — so it lives in the seeding/upgrade flow as its own entry point. Fails soft: with the pass unavailable, slots open empty and compile proceeds exactly as today, and an empty slot still cannot be approved into a blank registry entry.
- **Anchors are verified, not requested (ADR-056).** Phase A's acceptance chain gains a third rung after parse and schema: every anchor of every directive and prohibition must quote the parent `.md` byte-exactly at the line range it records, or the dispatch FAILS and rolls back — never a warning. Provenance is measured rather than assumed: three successive extractor-prompt revisions moved the anchor error rate 1/203 → 5/200 → 1/184 on the frozen SPEC-011 fixture set and never reached zero, and the most specific instruction did not outperform the vaguest. The failure is invisible on inspection (the quote is real prose; only the recorded range is wrong), so the failure message names the offending anchor, its recorded range, and **what actually sits at those lines**. Stricter than drift detection on purpose — drift tolerates re-wrapped prose, the generation boundary does not, because an extractor reading the exact bytes has no reason to produce a quote that is not a byte slice of them. A sidecar with zero items is accepted without reading the parent (a measured zero); items present with an unreadable parent fails as unmeasured. Same change fixes the schema-dispatch defect it exposed: both validating call sites hardcoded the v1 schema, so the gov-sidecar.v2 corpus migration reported **70 of 82 valid sidecars as schema failures** — `schema_version` now selects the schema in one place, failing closed on an undeclared or unknown version.

- **BREAKING (plan flows): criteria sidecar is now spec-only (ADR-045).** `/edikt:sdlc:plan`'s docs described the v0.4 state-bearing sidecar shape that `bin/edikt verify` strict-rejects with exit 2. The sidecar now matches the binary exactly (shape shipped as `templates/schemas/plan-criteria.v1.schema.json`); evaluation state (`status`, `fail_count`, `fail_reason`, `block_reason`, `last_evaluated`) moves to `.edikt/state/plan-eval/PLAN-<slug>-eval.json` (`plan-eval-state.v1.schema.json`), written by the evaluator flow and `phase-end-detector.sh`, read by `post-compact.sh`. Evaluation history is machine-local (`.edikt/state/` is gitignored); the committed record remains the verdict JSONs (ADR-025). Migrate legacy sidecars once with `/edikt:sdlc:plan --sidecar-only <slug>`.
- **Configurable artifact-ID schemes.** New `ids.fr_pattern` / `ids.sr_pattern` / `ids.ac_pattern` config keys let projects use component-coded ids (e.g. `FR-PR-001`); the PRD ship flow resolves the configured pattern and errors clearly on non-matching arguments instead of silently re-prompting. PRD/SPEC sidecar schemas relax to a permissive superset (skills enforce the configured strict form).
- **Mid-session agent dispatch fallback (ADR-047).** Agents installed by `/edikt:init` register only at session start; routing flows now fall back to a `general-purpose` agent that adopts the persona file, and init/agents/upgrade print the restart requirement. Fixes init step 4b failing to dispatch the sidecar-extractor it had just installed.
- **sidecar-extractor turn budget.** `maxTurns` raised to 8 with auxiliary reads made optional and resource paths resolved absolutely — fixes silent "completed but no output" extractions in consumer projects; compile commands stage the schema under `.edikt/schemas/`.
- **Payload VERSION stamped at release (fixes upgrade-pin warning).** The release workflow now writes the tag into the payload's `VERSION` and asserts it post-tar; `edikt install`/`upgrade` also stamp `versions/<tag>/VERSION` from the tag. Payloads built from an rc-suffixed source tree no longer make every pinned project warn `this project pins edikt X but the active version is Y`.
- **Dropped dead `Write(**)` allow rule (ADR-046, amends ADR-017).** Claude Code matches file-writing tools against `Edit(path)` rules only; the rule produced a warning on every headless run.
- **Typed hook channel, capture gates, and corpus reclassification (ADR-050/051/052, GL-001, INV-012).** Stop-channel hooks emit typed records with MANDATORY subjects, a per-repo surfaced-ledger with `edikt hook ack/held/unack` (visible, reasoned, expiring suppression — auto-fix of governance state is rejected outright), G0 corpus checks before adr-candidates fire, and retired-artifact skip-awareness in the stale scan. GL-001 (the corpus's first guideline) encodes the capture gates — burden of proof on capture, reviewer default DEMOTE — enforced by required template sections (Considered Options, Reversal cost, Falsifiable by) and gate-running intake interviews. INV-002 now codifies the visible-amendment trail (ADR-051); permit lists moved out of ADR bodies to `templates/permits/tier2-verbs.yaml` (ADR-052, superseding ADR-031/033); ADR-003/014/019 demoted; ADR-030's NEVER promoted to INV-012; doctor detects dual-scope hook registration and offers (never silently performs) the cleanup.
- **Zero-file extractor dispatches now fail loudly (RCP field run, bok-services).** Phase A's runner verifies the sidecar actually landed on disk after each dispatch — a `claude` exit 0 with no file written (the stale-agent-definition failure mode) is now a per-task error naming the cause, instead of two silent 20+-agent rounds burning ~30k tokens each. `edikt doctor` additionally warns when an installed agent copy (project `.claude/agents/` or user-level `<claude-root>/agents/`) differs from the active payload template without an `<!-- edikt:custom -->` marker, since Claude Code caches agent definitions at session start.
- **Frontmatter-retired artifacts are excluded from compile (bok-services #2).** Discovery now honours frontmatter `status: superseded` / `status: deprecated` (any `superseded…` value), not just the bolded body `**Status:**` line — and skip-listed artifacts are excluded from Phase A dispatch, Phase B merge, and the verify gate alike, so a retired ADR's leftover or hand-written placeholder sidecar is announced as inert ("safe to delete") instead of compiling duplicate directives.
- **`next-id` computes max+1 and reports duplicates (bok-services #3).** Numbering was count-based, so corpus gaps or duplicate ids (two `SPEC-001-*` dirs) produced a "next" id that already existed on disk. Duplicate numbers are now surfaced as a WARNING line in the live block.
- **`gov compile`'s verify gate is scoped to governance sidecars (bok-services #4).** The post-compile gate now runs `verify all --gov-only`: prd / spec / plan verifies routinely reference deliberately-unbuilt future work and were turning every WIP-project compile into an error exit. Those classes keep their own runners. Phase A also emits a 30s heartbeat while extractions are in flight, and lock contention on `compile.lock` is announced ("held by another process — waiting") instead of blocking silently.
- **Anchor autorepair handles non-byte-exact quotes (bok-services #5).** Staleness and repair now fall back to whitespace-normalized matching across multi-line windows, so quotes with joined wrapped lines or stripped bullets/indentation re-anchor deterministically in one pass instead of whack-a-mole LLM re-dispatch (on the dogfood corpus this resolved 24 anchors with zero LLM calls). The extractor prompt's allowed-keys contract now lists `paths` / `scope` / `prohibitions`, spells out the per-directive key set, and forbids per-directive `scope:` (a `KnownFields` hard error).
- **`edikt verify` accepts both `PLAN-<id>` and bare `<id>` (bok-services #6).** Passing the sidecar's own stem no longer looks up `PLAN-PLAN-…-criteria.yaml`.
- **`CLAUDE_CONFIG_DIR` support.** The Claude-root resolver now honours Claude Code's own profile-selector env var: precedence is `CLAUDE_HOME` (edikt's explicit override) → `CLAUDE_CONFIG_DIR` → `~/.claude`. Multi-profile setups previously got edikt-managed files (notably the managed `permissions` block in `settings.json`) written to `~/.claude` — a directory no session under the active profile reads — with no diagnostic. `edikt doctor` now also warns when `CLAUDE_CONFIG_DIR` is set but overridden by `CLAUDE_HOME` to a different directory. Default behaviour with neither var set is unchanged.

## v0.6.0 (2026-05-24)

> **MIGRATION REQUIRED**
>
> v0.6.0 introduces sidecar architecture. After installing the v0.6.0 launcher, run `/edikt:upgrade` (or `edikt migrate sidecars --apply` for headless flows) to migrate every existing ADR, Invariant Record, and guideline from in-body sentinels to co-located `<artifact>.edikt.yaml` sidecars. **`/edikt:gov:compile` refuses to run until the migration is applied.** Fresh projects (no legacy sentinels) get a no-op scan and continue normally.

The largest release since v0.1.0. Governance metadata moves out of prose into co-located sidecars, the compile pipeline becomes deterministic, and a new verification layer makes completion claims falsifiable rather than self-reported. v0.5.x is retracted — v0.4.x users upgrade directly to v0.6.0.

### Sidecar architecture

- **BREAKING:** Governance directives move from in-body sentinel blocks to co-located `<artifact>.edikt.yaml` sidecars. edikt no longer writes to your ADR / Invariant / guideline `.md` files — the boundary between human-owned bytes (`.md`) and tool-owned bytes (`.edikt.yaml`, `.claude/rules/governance/*.md`) is now structural.
- **Deterministic two-phase compile.** A resync pass refreshes only the sidecars that are stale (the one step that calls an LLM); a merge pass renders the rule files with no LLM at all, so it is reproducible and fast — under 5s cold, under 500ms when nothing changed. `gov compile --check` is CI-safe and exits non-zero on stale sidecars.
- `edikt migrate sidecars` lifts legacy and v0.5.x artifacts into sidecars. `--dry-run` is mandatory before `--apply`; idempotent and fence-aware.
- Editing one sidecar regenerates only its rule file.
- `/edikt:adr:review`, `/edikt:invariant:review`, `/edikt:guideline:review` cross-check each sidecar against its prose body and warn on drift (read-only).

### Falsifiable verification

The governance layer stops trusting self-reported completion. Every mechanically-checkable rule can carry an executable `verify:` command, graded on whether it actually runs code and asserts a property — not whether it matches a pattern an agent can satisfy without doing the work.

- **`bin/edikt verify gov|prd|spec <id>` and `verify all`** execute every `verify:` under bash with a 30-second timeout and a clear exit-code contract; per-run reports persist under `.edikt/state/verify/`. `gov compile` runs the gate after merging.
- **Verify-gate hook.** A pre-edit hook detects completion-claim edits — flipping a sidecar to passing, marking a plan row done, ticking an acceptance-criteria box — and blocks them unless a fresh verify report was read in the same turn. Bypass envelope for the migrate / compile / upgrade flows.
- **Intent-aware diff verification.** `/edikt:gov:verify-diff` evaluates a diff against each directive's stated intent and its falsifying observation rather than the raw wording, so the check resists generator-controlled phrasing.
- **Cheat-rate benchmark.** `bin/edikt gov benchmark cheat-rate` dispatches an adversary model that tries to satisfy a `verify:` without honoring its intent; the aggregate cheat-rate carries a soft ceiling so weak verifies surface before they ship.
- **Human approval for behavioral verifies.** `bin/edikt sidecar approve` and `/edikt:sidecar:approve` capture the approval a behavioral verify requires before it compiles.
- **Compile-quality grader.** `/edikt:gov:grade-compile` scores the compiled governance tree on four editorial dimensions (read-only).

### Post-flight review pipeline

- **`/edikt:sdlc:post-flight`** composes criteria-verify + governance verifier + specialist review + synthesis into one deduplicated report under `.edikt/state/post-flight/`, and gates a plan phase's completion on the combined verdict.
- Fires automatically after a phase, but only when the criteria verify passes; every dispatch-failure mode degrades gracefully without losing the pass signal. Kill-switches: `EDIKT_DISABLE_POST_FLIGHT=1` and `post-flight.enabled: false`.

### PRD v2 and the SDLC chain

- **PRD v2 — split artifact.** Every PRD is a narrative `.md` plus a structured `.yaml` sidecar (functional requirements, acceptance criteria, protections), so multi-turn editing can't corrupt the structured data. v1 PRDs still load. Five non-skippable forcing questions; `solo | team | platform` rigor calibration drives the review threshold (70 / 80 / 90%).
- **Stable IDs end-to-end** — requirement → spec requirement → plan phase → test; `/edikt:sdlc:drift` flags requirements uncovered by any spec.
- New commands: `/edikt:sdlc:prd-review`, `/edikt:sdlc:spec-review`, `/edikt:sdlc:discovery`, plus PRD lifecycle verbs (`ship | supersede | deprecate | cancel`).
- JSON Schemas for the sidecars drive editor autocomplete via `yaml-language-server`.

### Governance accuracy

- Extraction is more faithful: file-path inference, lifecycle-scope defaults, prohibitions synthesized from rejected options, and modality preservation so contingency prose ("Fallback:", "Alternatively:", …) is no longer promoted to a hard requirement.
- `/edikt:adr:enrich` and `bin/edikt sidecar add-manual-directive` add a manual directive to a sidecar without editing an accepted ADR.
- Doctor gains rejected-options coverage, orphan manual-reference, routed-source, sidecar-verify coverage, and verify-gate posture checks.

### Platform, security & harness

- **Single Go binary** (`bin/edikt`) replaces the bash launcher; cross-compiled for macOS/Linux × arm64/amd64, with cosign-signed release assets and a Homebrew tap.
- **The binary never spawns an LLM** — agent dispatch lives in the markdown commands, executed by whichever host agent you run. Enforced by a CI gate, so the binary stays portable across host agents.
- Install and upgrade use tag-pinned, checksum-verified, cosign-verified download paths; `settings.json` is written with JSON-aware substitution and a managed-region integrity sidecar so an upgrade can't silently clobber your edits.
- Pre-push hook enforces edikt's own invariants (markdown-only command surface, immutable accepted decisions, structured-JSON hooks).

### Breaking changes

- Sidecar architecture replaces in-body sentinels; migration is mandatory on first upgrade.
- The pre-edit managed-region guard now scans only `CLAUDE.md`, `settings.json`, and `.edikt/` — edits to governance `.md` files no longer trip it.
- Behavioral verifies require human approval before they compile.
- Deprecated command stubs removed (`commands/deprecated/`) — intent-based routing handles discovery. `/edikt:compile` → `/edikt:gov:compile`, `/edikt:plan` → `/edikt:sdlc:plan`, `/edikt:prd` → `/edikt:sdlc:prd`, with the rest grouped under `gov` / `sdlc` / `docs`.
- SDLC reviews are namespaced under `sdlc:` and disambiguated (no aliases): `/edikt:sdlc:review` → `/edikt:sdlc:code-review` (it reviews the implementation), and the document reviews are `/edikt:sdlc:prd-review` and `/edikt:sdlc:spec-review`. Update any references.

## v0.5.1 (2026-05-01) — retracted, never released

> **Retracted.** v0.5.1 was cut during development but never published as a release. The packaging work below ships in v0.6.0. This section is kept for historical context only — do not install v0.5.x; the launcher refuses to activate it.

Patch release: multi-platform binaries.

v0.5.0 shipped a single linux-amd64 binary for everyone, breaking macOS Homebrew installs (Mach-O vs ELF mismatch). v0.5.1 fixes packaging:

- Release workflow cross-compiles for darwin-arm64, darwin-amd64, linux-arm64, linux-amd64.
- Asset naming: `edikt-v0.5.1-<goos>-<goarch>.tar.gz`. SHA256SUMS covers all four launchers + payload.
- Homebrew formula uses `on_macos`/`on_linux` × `on_arm`/`on_intel` blocks, served from the right asset per platform.
- `install.sh` detects `uname -s` / `uname -m` and fetches the matching tarball.
- No code or governance changes — pure packaging fix.

If you installed v0.5.0 via Homebrew on macOS: `brew upgrade edikt`. If via curl on Linux: `edikt upgrade` is a no-op (already on the right binary).

## v0.5.0 (2026-04-29) — retracted, never released

> **Retracted.** v0.5.0 was cut during development but never published as a release. The Go-binary rewrite, release signing, and security hardening below ship in v0.6.0 — the first public release of this line. This section is kept for historical context only — do not install v0.5.x; the launcher refuses to activate it.

First release with a pure Go binary, full release-integrity signing, and the security-hardened hook surface. Two themes: **edikt is now a single signed binary**, and **the security audit findings are closed with new invariants that prevent regression**.

### Highlights

- **Pure Go binary.** `edikt` is now a single static Go binary (`tools/edikt/`). The previous `edikt-shell` POSIX helper is deleted; `edikt migrate` is native Go. No runtime dependency on bash for user-facing commands.
- **Sigstore keyless release signing.** Every release publishes `SHA256SUMS.sig.bundle` signed by the release workflow's GitHub OIDC identity. `install.sh` and `edikt upgrade` verify with `cosign verify-blob` before extracting any artifact. Without cosign, install aborts unless `EDIKT_INSTALL_INSECURE=1` is set (loud banner).
- **Versioned payload layout + rollback.** Payloads live at `~/.edikt/versions/<tag>/` with a `current` symlink and `lock.yaml` tracking active, previous, pinned. `edikt upgrade` and `edikt rollback` swap generations atomically. Migrations carry forward and are not rolled back.
- **Homebrew distribution.** `brew install diktahq/tap/edikt` installs the launcher; `edikt install` fetches the payload. Launcher and payload update independently.
- **Evaluator verdict persistence.** Phase-end evaluator writes structured JSON to `docs/product/plans/verdicts/<plan>/phase-<N>.json` and updates the criteria sidecar in-place after every run. The plan harness rejects PASS for test-command criteria without `evidence_type: "test_run"` — coerced PASS verdicts are forced to BLOCKED. Existing `done` phases are grandfathered on first upgrade.
- **Directive hardening + governance benchmark.** Directive sentinels gain `canonical_phrases` and `behavioral_signal` fields (backward-compatible). New `/edikt:gov:benchmark` tier-2 command runs adversarial prompts against every governed directive. `/edikt:adr:review --backfill` retrofits `canonical_phrases` onto existing ADRs with per-entry approval. `/edikt:gov:compile` detects orphan ADRs with warn-then-block semantics. `/edikt:doctor` verifies every ADR/INV in the routing table exists on disk.
- **`gov:compile` schema-completeness gate.** The compile no longer silently produces `governance.md` from sentinel blocks missing required fields (`source_hash`, `directives_hash`, `compiler_version`, `manual_directives`, `suppressed_directives`). Aborts with a redirect to the per-artifact compile commands. The inline-fallback that wrote non-conforming blocks via the deprecated `content_hash` field is removed — `<artifact>:compile` is the only sentinel-writing path.

### Security hardening

The v0.5.0 security audit closed the following failure classes and locked them behind new invariants. Six new invariants, four new ADRs — each one prevents an entire category of regression, not a single bug.

#### New invariants

- **Hooks emit structured JSON**, never shell-concatenated strings. Every hook uses `python3 json.dumps` with untrusted values passed as argv. CI lint fails on `echo '{'` / `printf '{'` in hook scripts.
- **Hooks never instruct Claude to execute shell built from untrusted text.**
- **Managed-region integrity is verified before overwrite.** Markdown sentinels use byte-range overlap checks (not regex over `old_string`); `settings.json` uses an out-of-band sidecar at `~/.edikt/state/settings-managed.json`.
- **Externally-controlled inputs are shape-validated before use,** with NFKC + casefold + whitespace-strip normalization so Unicode lookalikes cannot bypass allowlists.
- **Benchmark and test sandboxes are hermetic.** No copy of the host's `~/.claude/settings.json`, user-global settings, or hooks; `setting_sources: ["project"]` only; `shutil.copytree(..., symlinks=True)` with a realpath guard.
- **Release install URLs are tag-pinned, never branch-tracking.** CI fails on `raw.githubusercontent.com/.../main/` or `releases/latest/download/` in `README.md`, `website/`, or `.github/workflows/`.

#### New ADRs

- **Release integrity and Sigstore keyless signing.**
- **Default permissions posture** in `settings.json.tmpl`: 23 deny patterns, 17 allow entries, `defaultMode: askBeforeAllow`. See `docs/guides/permissions.md`.
- **Evaluator verdict schema** with per-criterion `evidence_type`.
- **Narrow carve-out for four security-rewritten hooks.**

### Testing and CI

- **Three-layer harness.** Layer 1: hook unit tests with JSON fixtures (9 suites). Layer 2: Agent SDK integration tests against real Claude (6 tests + 4-test regression museum). Layer 3: sandboxed runner — `$HOME`, `$EDIKT_HOME`, `$CLAUDE_HOME` redirected to per-run temp. No test contaminates developer state.
- **CI gates.** Layers 1 + 3 on every PR. Layer 2 on tag push (requires `ANTHROPIC_API_KEY` secret).
- **Governance integrity tests.** Offline verification of sentinel hashes, routing table linkage, config schema completeness.

### Breaking changes — upgrade notes

- **Install URL changed.** Update bookmarks and CI scripts from `raw.githubusercontent.com/.../main/install.sh` to `https://github.com/diktahq/edikt/releases/download/v0.5.0/install.sh`.
- **New default permissions may prompt.** First-time Claude invocations of `curl http://` or other denied patterns now produce a permission prompt. Allow once if legitimate. User-added permissions belong in a `userPermissions` top-level key (outside the managed region).
- **Install requires cosign.** Set `EDIKT_INSTALL_INSECURE=1` to bypass (loud banner). Recommended: install cosign first.
- **`/edikt:gov:compile` evidence gate.** Existing `done` phases are grandfathered (`meta.grandfathered: true`) — no regression. New phases require `evidence_type: "test_run"` for test-command criteria.
- **`/edikt:gov:compile` aborts on incomplete sentinels.** First-time adoption on a project without sentinels now redirects to `/edikt:adr:compile`, `/edikt:invariant:compile`, `/edikt:guideline:compile` (each supports a no-arg "process all" invocation). Run those once to populate sentinels under the v0.5.0+ schema, then run `gov:compile`.
- **Multi-sentence directives warn.** Directives without `canonical_phrases` produce a compile warning in v0.5.0 (no block). Run `/edikt:adr:review --backfill` to retrofit. Hard-fail is targeted for a subsequent release.

### Rollback

`edikt rollback v0.5.0` restores `~/.claude/settings.json` from the pre-upgrade backup, removes the managed-region sidecar and grandfather stubs. Idempotent. Backup preserved at `~/.edikt/backup/pre-v0.5.0-<ts>/`.

---

## v0.4.3 (2026-04-14)

### Bug fixes

- **Phase-end evaluator now actually runs.** The phase-end evaluator relied on Claude voluntarily following instructions in plan.md to invoke it. When users executed plan phases directly (the common flow), the evaluator was never triggered. Added `phase-end-detector.sh` — a new Stop hook that detects phase completion signals in Claude's output, finds the in-progress phase from the active plan, and auto-invokes the headless evaluator with the phase's acceptance criteria. Logs `phase_completion_detected` and `phase_evaluation` events to `~/.edikt/events.jsonl`.
  - Detection patterns: "Phase N complete/done/finished/implemented", "Implemented phase N", "PHASE N DONE" completion promise format
  - Respects `evaluator.phase-end: false` config to disable
  - Test override: `EDIKT_EVALUATOR_DRY_RUN=1` to detect without invoking claude -p, `EDIKT_SKIP_PHASE_EVAL=1` to skip entirely

- **Upgrade no longer silently overwrites user customizations.** `/edikt:upgrade` compared installed agents against current templates using a simple hash diff and reported any difference as "template updated ⬆" — misleading language that prompted users to accept and lose their customizations. Now classifies diffs into three buckets:
  - **PURE EXPANSION** — template added content, no user content removed. Auto-applied.
  - **PATH SUBSTITUTION** — only paths differ (e.g., `docs/architecture/decisions/` → `adr/`). Flagged as user divergence.
  - **USER DIVERGENCE** — installed file has content not in the template. Prompts individually with diff preview and options: apply template (lose customizations), keep mine (add `<!-- edikt:custom -->` marker), or skip.

- **Evaluator could silently degrade to read-only PASS.** When invoked as a subagent (directly via the Agent tool, or as a fallback from headless), the evaluator inherited the parent session's permission sandbox — which may deny Bash even when the agent's `tools:` frontmatter declares it. With no way to signal "I couldn't verify this," the evaluator fell back to read-only inspection and returned PASS verdicts on acceptance criteria that required test execution.

### Features

- **BLOCKED verdict.** Both evaluator templates (`templates/agents/evaluator.md` and `templates/agents/evaluator-headless.md`) now declare BLOCKED as a valid per-criterion and overall verdict. Rule added: "if a criterion requires execution and execution is unavailable, verdict is BLOCKED — never PASS." The subagent template gained a Capability Self-Check section that probes Bash availability before claiming verdicts.

- **Visible evaluator fallback.** `/edikt:sdlc:plan` now attempts headless first when `evaluator.mode: headless`, falls back to subagent on headless failure with a visible `⚠ EVALUATOR FALLBACK` banner naming the reason and recovery hint, and emits a `✗ EVALUATION FAILED` banner when both modes fail. BLOCKED verdicts now surface per-criterion with recovery hints; the progress table gained a `blocked` state. No silent degradation paths remain.

- **Doctor evaluator probe.** `/edikt:doctor` now probes the evaluator: checks `claude` CLI is on PATH, runs a headless sanity call (`claude -p "echo ok"`), verifies both evaluator templates exist, and reports whether `evaluator.mode` is explicitly set. Each failure has actionable remediation (`claude login`, `/edikt:upgrade`, `/edikt:config set evaluator.mode headless`).

- **`--eval-only {phase}` flag on `/edikt:sdlc:plan`.** Re-run evaluation on a specific phase without re-running the generator. Recovery path for BLOCKED verdicts after the user has fixed the underlying cause (e.g. switching `evaluator.mode` to headless). Routes through the existing Phase-End Flow — no verdict-logic duplication. Optionally combines with `--plan {slug}` when multiple plans exist.

### Governance

- These changes form one decision: headless default, subagent as fallback, BLOCKED over silent PASS, visible warnings, doctor probe, no silent degradation.

### Tests

- 17 new tests in `test-phase-end-detector.sh` covering completion pattern detection, config respect, loop prevention, correct phase selection, event logging, and no-false-positive cases.
- 11 new assertions in `test-v040-evaluator.sh` covering BLOCKED verdicts, Capability Self-Check, never-PASS rule, parent-sandbox warning, fallback/failed banners, `--eval-only` flag documentation, and doctor evaluator probe.

## v0.4.2 (2026-04-13)

### Bug fixes

- **Spec preprocessing.** Blank line between frontmatter and `!`` preprocessing block caused shell corruption. Added missing `argument-hint`.
- **Plan pre-flight skipped.** Pre-flight specialist review and criteria validation (steps 10-11) were ordered after the "Next: execute Phase 1" conclusion (step 9). Claude naturally stopped at the conclusion. Reordered: pre-flight is now steps 8-9, write file is step 10, output is step 11.
- **Audit inline mode.** `--no-edikt` jump target said "step 6" (agent-spawning) but inline audit mode was at step 11. Fixed.
- **Gov review premature conclusion.** "Next: Run /edikt:gov:compile" appeared before staleness detection still needed to run. Moved to actual conclusion.

### Tests

- 15 preprocessing format regression tests (no blank lines, argument-hint, awk integrity)
- 5 step ordering regression tests (plan, audit, review)
- 24 evaluator flow tests (pre-flight + phase-end + bypass protection)
- Version check no longer hardcoded

## v0.4.1 (2026-04-12)

### Bug fixes

- **Upgrade: new agent detection.** `/edikt:upgrade` now detects agent templates added in newer versions. Core agents (evaluator, evaluator-headless) are installed automatically. Optional agents are offered to the user with a description — declined agents are added to `agents.custom` so future upgrades skip them.
- **Upgrade: config migration.** `paths.soul` renamed to `paths.project-context`. Upgrade auto-migrates existing configs.
- **CodeRabbit review fixes.** Subagent-stop override check now matches agent + finding on the same line (was two independent greps). WEAK PASS exit code corrected to 0. .gitignore negation patterns fixed. BSD-only stat removed. Agent count corrected to 18 across website docs.

### Documentation

- Updated `project-context.md` for v0.4.0: hook count (9→13), agent count, quality gates, plan harness features.

## v0.4.0 (2026-04-11)

### Plan Harness: Iteration Tracking, Context Handoff, Criteria Sidecar

The plan command now tracks failure history, carries context across phase boundaries, and emits a machine-readable criteria sidecar.

- **Iteration tracking:** progress table with Attempt column (`N/max`), 6 statuses (`pending`, `in-progress`, `evaluating`, `done`, `stuck`, `skipped`). After each evaluation failure, fail reasons are forwarded to the next attempt. Escalation warning at 3 consecutive failures on the same criterion. Phase goes `stuck` at max attempts (configurable, default 5) with human decision prompt.
- **Context handoff:** each phase has a `Context Needed` field listing files to read before starting. Artifact Flow Table maps producing phases to consuming phases. PostCompact hook re-injects context files, attempt count, and failing criteria after compaction.
- **Criteria sidecar:** `PLAN-{slug}-criteria.yaml` emitted alongside plan markdown. Per-criterion status tracking (pending/pass/fail), verification commands, fail counts. Evaluator reads and updates the sidecar — no markdown parsing needed.

### Evaluator: Headless Execution and Configuration

The evaluator now runs as a separate `claude -p` invocation with zero shared context from the generator session.

- **Evaluator config:** new `evaluator` section in `.edikt/config.yaml` with 5 keys: `preflight` (toggle pre-flight), `phase-end` (toggle evaluation), `mode` (headless or subagent), `max-attempts` (stuck threshold), `model` (sonnet/opus/haiku).
- **Headless mode (default):** evaluator runs via `claude -p --bare` with `--disallowedTools "Write,Edit"`. Fresh process, no shared context, no self-evaluation bias. Falls back to subagent when headless unavailable.
- **Protected agent:** evaluator templates are not user-overridable. Upgrade always overwrites them. Doctor warns on modifications. Plan blocks if template is missing.
- **LLM evaluator in experiments:** `--llm-eval` flag in experiment runner. Dual-mode: grep pre-check + LLM evaluation. LLM verdict is authoritative when both run. Three verdicts: PASS, WEAK PASS (all critical pass but important fails), FAIL. Severity tiers: critical (blocks), important (degrades), informational (logged only).

### Enforcement: Quality Gate UX and Artifact Lifecycle

Quality gates now log overrides with accountability, and artifact lifecycle is enforced uniformly across the SDLC chain.

- **Gate override logging:** overrides written to `~/.edikt/events.jsonl` with git identity (name + email). Three event types: `gate_fired`, `gate_override`, `gate_blocked`.
- **Re-fire prevention:** overridden findings don't fire again within the same session. Overrides cleared at session start.
- **Artifact lifecycle:** full status chain `draft → accepted → in-progress → implemented → superseded`. Plan auto-promotes `accepted → in-progress` when phase starts. Drift auto-promotes `in-progress → implemented` when no violations found.
- **Plan draft warning:** lists specific draft artifacts by name, offers proceed (with Known Risks) or stop.
- **Drift status filter:** skips `draft` and `superseded` artifacts, validates the rest.
- **Doctor:** flags spec-artifacts stuck in draft > 7 days. Parses both YAML frontmatter and comment header status formats.

### Breaking changes

- **Config key rename:** `paths.soul` → `paths.project-context`. `/edikt:upgrade` auto-migrates existing configs. Commands fall back to `soul` if `project-context` is not found.

### Documentation

- Updated `project-context.md` for v0.4.0: hook count (9→13), agent count (20→19), quality gates, plan harness features, context vs enforcement framing
- Fixed 12 pre-existing documentation gaps (stale agent/hook/command counts, old command names in AGENTS.md, missing index entries)
- Updated website: plan, gates, chain, features, doctor, drift pages with v0.4.0 features
- Removed stale AGENTS.md (Codex convention — edikt is Claude Code only)

### New config keys

```yaml
evaluator:
  preflight: true       # pre-flight criteria validation
  phase-end: true       # phase-end evaluation
  mode: headless        # headless | subagent
  max-attempts: 5       # max retries before stuck
  model: sonnet         # model for headless evaluator
```

## v0.3.1 (2026-04-11)

### Bug fixes

- **Init: guidelines path.** `/edikt:init` now writes `paths.guidelines` correctly.
- **VERSION stamp.** `VERSION` file updated to match release tag.
- **PRINCIPAL prefix.** Compile output no longer prefixes directives with `PRINCIPAL:`.
- **Review output.** `/edikt:sdlc:review` output formatting fixed.
- **SubagentStop hook: seniority prefix.** The fallback agent detection pattern matched "As Principal Architect" → `principal-architect` instead of `architect`, breaking slug lookup and gate matching. Now extracts only the role word.
- **Missing page.** Added `/edikt:guideline:compile` website page (was dead link).
- **Test fixes.** All 25 suites pass after v0.3.0 regressions.

### Artifact generation: JSONB support and domain class diagram

`/edikt:sdlc:artifacts` now handles projects using JSONB aggregate storage (common DDD pattern in PostgreSQL) and generates a domain class diagram alongside the data model.

- **Storage strategy detection.** When DB type is `sql` or `mixed`, the command scans spec content and migrations for JSONB signals (`jsonb`, `json column`, `aggregate storage`, `embedded entity`, `nested entity`, etc.). Detected strategy is shown in the state checkpoint and routing output.
- **Three entity modes in `data-model.mmd`.** When storage strategy is `jsonb-aggregate`, the ERD distinguishes physical tables (normal), JSONB-embedded entities (relationship label contains `jsonb`), and reference-only entities from external bounded contexts (relationship label contains `ref`). Makes nested structure visible instead of hiding it in JSONB column comments.
- **Domain class diagram (`model.mmd`).** New artifact type, always generated alongside the data model regardless of DB type. Mermaid `classDiagram` showing aggregate roots, value objects, entities, inheritance, composition, and domain methods. Reviewed by the architect agent.

### Configurable artifact spec versions

Artifact templates now use configurable spec versions instead of hardcoded values. Defaults updated to latest stable:

| Format | Previous | Now (default) |
|---|---|---|
| OpenAPI | 3.0.0 | **3.1.0** |
| AsyncAPI | 2.6.0 | **3.0.0** |
| JSON Schema | draft-07 | **2020-12** |

Teams can pin older versions in `.edikt/config.yaml`:

```yaml
artifacts:
  versions:
    openapi: "3.0.0"       # pin for tooling compatibility
    asyncapi: "2.6.0"      # pin if not ready for 3.0 breaking changes
    json_schema: "https://json-schema.org/draft/07/schema#"
```

The AsyncAPI template was updated for the 3.0 structure (separate `channels` and `operations` blocks replacing `publish`/`subscribe`). When pinning `asyncapi: "2.6.0"`, the agent uses the 2.x structure.

### New `/edikt:config` command

View, query, and modify `.edikt/config.yaml` with discovery, validation, and natural-language changes.

- **No args** — show all 34 config keys with current values and defaults
- **`get {key}`** — show a specific key's value, default, valid values, and which commands use it
- **`set {key} {value}`** — validate and write, with per-key validation rules

Protected keys like `edikt_version` cannot be set directly. Invalid values are rejected with explanation.

### `/edikt:team` deprecated — merged into init + config

`/edikt:team` served two purposes that belong elsewhere:
- **Member onboarding** → now in `/edikt:init`'s "existing project" path
- **Config management** → now in `/edikt:config`

When `/edikt:init` detects an existing `.edikt/config.yaml`, it runs member environment validation instead of saying "already initialized":
1. **Version gate** — blocks if installed edikt < project's `edikt_version`
2. **Environment checks** — git identity, Claude Code, MCP env vars (read dynamically from `.mcp.json`), `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB`, pre-push hook, managed settings
3. **Governance gap sync** — missing rules/hooks/agents offered for install
4. **Shared config display** — what's committed to git

The `team:` config block is no longer used. Legacy blocks in existing configs are ignored silently. The deprecated stub redirects to init and will be removed in v0.5.0.

## v0.3.0 (2026-04-10)

### Project Adaptation

edikt can now adapt to existing projects. The compile pipeline supports a **three-list directive schema** with hash-based caching, and introduces **Invariant Records** as the formal governance artifact for hard constraints.

- **Three-list schema:** every compiled sentinel block now carries `directives:` (auto-generated), `manual_directives:` (user-authored), and `suppressed_directives:` (user-rejected). The merge formula `effective = (directives - suppressed) ∪ manual` gives users full control over what ships without losing compile automation. Hash-based caching (`source_hash` + `directives_hash`) skips Claude calls when nothing changed.
- **Invariant Records:** formalized the governance artifact for non-negotiable constraints. Formalized "Invariant Records" as the governance artifact for hard constraints (short form: INV). Template follows Statement/Rationale/Enforcement structure. Compile extracts directives from the Statement section, preserving declarative absolute language.
- **Extensibility plumbing:** template lookup chain (`project .edikt/templates/` → inline fallback), `/edikt:guideline:compile` command, auto-chain (`<artifact>:new` runs `<artifact>:compile`).
- **Init adapt mode:** adapt mode for existing `.edikt/` directories. Template-less refusal for v0.3.0+ projects. (corrected 2026-08-19: style detection was never shipped)
- **Flexible prose input:** ADR/invariant/guideline creation accepts natural language with automatic reference extraction to existing governance.
- **Doctor + upgrade integration:** doctor reports template overrides and stale hashes. Upgrade respects project templates.

### Compile Improvements

Experiment-driven improvements to the compile output format. These changes improve how well Claude follows governance directives.

- **"No exceptions." reinforcement:** invariant directives derived from absolute-language Statements ("every", "all", "total") now get "No exceptions." appended. Experiments showed this phrase prevents Claude from rationalizing edge cases.
- **Reminders sentinel (`[edikt:reminders:start/end]`):** compile now generates pre-action interrupts: "Before writing SQL → MUST include tenant_id." Aggregated into a `## Reminders` section in governance.md. Capped at 10.
- **Verification checklist:** compile generates a `## Verification Checklist` section with grep-verifiable items Claude checks before finishing. Capped at 15 items.
- **Per-directive LLM compliance scoring** in `/edikt:invariant:review`, `/edikt:adr:review`, `/edikt:guideline:review`: scores each compiled directive on token specificity, MUST/NEVER usage, grep-ability, ambiguity, and friction risk. Manual directives held to the same standard.
- **New `/edikt:gov:score` command:** aggregate governance quality report — context budget, compliance metrics, manual directive health. JSON output for CI.

### Pre-flight Criteria Validation

The evaluator agent now supports a **pre-flight mode** that validates acceptance criteria BEFORE the generator starts. Classifies each criterion as TESTABLE/VAGUE/SUBJECTIVE/BLOCKED and proposes verification commands. The plan command (step 11) invokes pre-flight automatically, preventing wasted iterations on untestable criteria.

### Experiments

Pre-registered experiments measuring whether governance directives change Claude's output on real coding tasks. 8 experiments across 4 scenario types.

| Scenario | Baseline | Governance | Effect |
|---|---|---|---|
| Existing codebase | PASS | PASS | Absent — code patterns self-teach |
| Greenfield | VIOLATION | PASS | **Present** — governance prevents architecture/tenant violations |
| New domain on existing | VIOLATION | PASS | **Present** — governance catches log/SQL misses |
| Long context (N=2) | 1/2 VIOLATION | 0/2 PASS | **Present** — governance stabilizes under context pressure |

Key findings: governance has measurable effect on greenfield and new-domain code. Directive format matters — MUST/NEVER with literal code tokens outperforms prose. Long context degrades convention compliance; governance in `.claude/rules/` survives because it's loaded separately from the conversation. Full methodology and results in `test/experiments/`.

### New commands

- `/edikt:gov:score` — aggregate governance quality scoring for CI

## v0.2.3 (2026-04-09)

### Compile schema version

`/edikt:gov:compile` now stamps generated governance files with a **compile schema version** — a small integer independent of edikt's marketing version — instead of the edikt version at compile time.

**Problem this fixes:** before v0.2.3, `.claude/rules/governance.md` was stamped with `version: "<edikt-version>"`, conflating two unrelated cadences. Every edikt point release (even pure bug fixes) implied governance was stale and needed regeneration, but the compile output format hadn't actually changed. In the dogfood repo, we kept hand-editing `governance.md`'s version via `sed` on each release to keep a test green — the file ended up lying about its own provenance (version said v0.2.2 but the compile timestamp was frozen at March 25).

**New format:**

```yaml
---
paths: "**/*"
compile_schema_version: 2
---
<!-- edikt:compiled — generated by /edikt:gov:compile, do not edit manually -->
<!-- compiled_by: edikt v0.2.3 -->
<!-- compiled_at: 2026-04-09T10:30:00Z -->
```

Three fields, three purposes:

- **`compile_schema_version`** (YAML, enforced) — identifies the output format contract. `1` = v0.1.x flat governance, `2` = v0.2.x topic-grouped rule files. `/edikt:doctor` checks it against the constant declared in `commands/gov/compile.md` and recommends `/edikt:gov:compile` only when the format has actually changed.
- **`compiled_by`** (HTML comment, informational) — which edikt version ran compile. Diagnostic only, never enforced.
- **`compiled_at`** (HTML comment, informational) — ISO8601 timestamp. Diagnostic only, never enforced.

**Consequences:**
- No more false-positive staleness warnings on point releases. Users only see "regenerate governance" when the compile schema actually changed.
- Point releases can ship bug fixes without implying anything about compile output compatibility.
- `/edikt:doctor` gets smarter about stale governance detection.
- `/edikt:upgrade` has a new step that checks the project's schema version against the installed compile schema and recommends (but does not auto-run) regeneration when they diverge.
- Dogfooding stops hand-editing `governance.md`'s version field. The dogfood file now uses the new format honestly.

### Installer UX fixes

Three bug reports from real installs, all fixed in the same release.

- **No prompt on `curl | bash`.** The interactive "global vs project" prompt was skipped silently when stdin was a pipe (the common `curl -fsSL ... | bash` invocation). Now the installer reads from `/dev/tty` when available, so the prompt fires even when stdin is consumed by the curl pipe. Falls back to `--global` only when there's no TTY at all (CI, fully redirected).
- **Commands duplicated across global and project locations.** When a user installed globally in a directory that already had a project-local edikt install (either from a prior `--project` run, or from the dogfood repo itself), Claude Code ended up loading commands from both `~/.claude/commands/edikt/` and `.claude/commands/edikt/`, producing duplicates in the skill list. The installer now detects this condition at startup and emits a yellow warning pointing at the exact paths and the `rm -rf` to clean them up. Never auto-deletes.
- **No detection of existing install before project install.** If a user ran `install.sh --project` in a directory where `~/.edikt/VERSION` already existed, the two installs would silently overlap. Same detection now fires a warning for this case too. Both detection paths share the same `HAS_GLOBAL` / `HAS_PROJECT` flags.
- **New test scenarios in `test/test-install-e2e.sh`** — scenarios 6 and 7 cover the duplication-warning paths (6 = global install with leftover project files; 7 = project install with existing global install). Total scenarios now: 7. Total assertions: 28.

### Tests

- **New `test/test-v023-regressions.sh`** (21 assertions) — verifies `COMPILE_SCHEMA_VERSION` is declared in compile.md, output templates emit the new format, doctor.md checks the schema version, upgrade.md documents the migration step, and the dogfood governance file matches the constant.
- **`test-e2e.sh` version check refactored** — no longer enforces `GOV_VER == FILE_VER`. Instead it validates that `compile_schema_version` in the dogfood governance file matches the `COMPILE_SCHEMA_VERSION` constant in `commands/gov/compile.md`.

## v0.2.2 (2026-04-08)

Critical bug-fix release. The v0.2.1 installer was silently broken on the v0.1.x → v0.2.x upgrade path.

### Installer: upgrade from v0.1.x was silently broken

- **`((BACKUP_COUNT++))` under `set -euo pipefail` killed the installer on the first backup.** Postfix `++` returns the pre-increment value (`0` on the first call), which bash's `set -e` treats as a failure and exits the script. Symptoms: the cleanup loop removed *nothing*, the new namespaced commands were *never* installed, old flat files stayed in place, and the installer exited without any error message. This shipped in v0.2.1 and affected everyone upgrading from v0.1.x via `curl | bash`. Fixed by using `BACKUP_COUNT=$((BACKUP_COUNT + 1))`.
- **New integration test** (`test/test-install-e2e.sh`) — 22 assertions across five scenarios: fresh install, upgrade from v0.1.x, user-customized file preservation, network failure abort, and repeated-install idempotency. Shims `curl` with a mock that serves files from the local repo, so the full `install.sh` runs end-to-end against a fake `$HOME` in `/tmp`. This is the test we wished existed before v0.2.0 shipped — it caught the v0.2.1 regression immediately.

### `/edikt:upgrade`: migrate v0.1.x command references

- **New step 5 in `/edikt:upgrade`: rewrite old flat command references in project files to their new namespaced equivalents.** Projects initialized with v0.1.x have hardcoded references to `/edikt:adr`, `/edikt:plan`, `/edikt:compile`, etc. in their `CLAUDE.md` managed block and in compiled rule packs. Previously, `/edikt:upgrade` only migrated the *sentinel format* (HTML → visible) and left the *content* inside the sentinels untouched. Now upgrade runs a targeted string-replace across all 15 moved commands, scoped to edikt-owned content only (the CLAUDE.md managed block and rule pack files marked with `edikt:generated` or `edikt:compiled`). User content outside the managed blocks is never touched.
- **Idempotent and safe:** the instruction tells Claude to match only occurrences NOT already followed by `:`, using surrounding context (backticks, punctuation, end-of-line) for disambiguation. Running upgrade twice is a no-op.

## v0.2.1 (2026-04-08)

Bug-fix release following v0.2.0 field reports.

### Installer upgrade path

- **Old flat commands no longer linger after upgrade.** v0.1.x installed commands like `~/.claude/commands/edikt/adr.md`, `plan.md`, `compile.md` at the top level. v0.2.0 moved them into namespaces but the installer never removed the old files, so users saw both `/edikt:adr` (stale) and `/edikt:adr:new` (new) in their command list. The installer now deletes the 15 moved v0.1.x commands before installing new files, with backup. User-customized files (marked with `<!-- edikt:custom -->`) are preserved.
- **Silent curl failures now abort the install.** Every `curl -o` call now goes through a `_fetch` helper that enforces `--retry 2`, `--max-time 30`, non-empty download verification, and exits with an error on failure. Previously a network blip during `curl | bash` could leave files partially updated without any warning.

### `/edikt:init` ADR path adoption

- **init now configures `paths.decisions` to match detected ADR locations.** Previously, init detected existing ADRs in folders like `docs/decisions/` and offered to import them, but the import flow hardcoded the destination to edikt's default (`docs/architecture/decisions/`) and never wrote the detected path into `.edikt/config.yaml`. Users ended up with ADRs in one place and edikt looking for them somewhere else — `/edikt:gov:compile` and `/edikt:status` reported zero ADRs.
- New prompt: **[1] Adopt** (keep ADRs where they are, configure edikt to use that path), **[2] Migrate** (move to edikt's default layout), **[3] Skip**. Same flow for invariants.

### Command documentation cleanup

- **Seniority prefixes removed from `/edikt:sdlc:review` reviewer lenses.** The command documentation still labeled agents as `Principal DBA`, `Staff SRE`, `Staff Security`, `Senior API`, `Principal Architect`, `Senior Performance` — inconsistent with the agent templates which dropped seniority prefixes in v0.2.0. Now just `DBA`, `SRE`, `Security`, `API`, `Architect`, `Performance`.

### Website content

- **Fixed 10 dead links in `website/governance/chain.md`, `website/governance/compile.md`, `website/governance/drift.md`, and `website/commands/brainstorm.md`** — they referenced old flat command paths (`/commands/prd`, `/commands/spec`, `/commands/plan`, etc.) that broke the v0.2.0 VitePress deploy. Now use namespaced paths (`/commands/sdlc/prd`, `/commands/gov/compile`, etc.).

### Test coverage

- New `test/test-v021-regressions.sh` — 36 assertions guarding against all five v0.2.1 bugs so they can't silently return.

## v0.2.0 (2026-03-31)

### Intelligent Compile — topic-grouped rule files

`/edikt:compile` no longer produces a single flat `governance.md`. It now generates **topic-grouped rule files** under `.claude/rules/governance/` — each topic file contains full-fidelity directives from all sources (ADRs, invariants, guidelines), loaded automatically by path matching.

- **Directive sentinels** — ADRs and invariants can include `[edikt:directives:start/end]` blocks with pre-written LLM directives. Compile reads these verbatim — no extraction, no distillation.
- **Routing table** — `governance.md` becomes an index with invariants + a routing table. Claude matches task signals and scopes to load relevant topic files.
- **Three loading mechanisms** — `paths:` frontmatter (platform-enforced on file edits), `scope:` tags (activity-matched for planning/design/review), and signal keywords (domain-matched).
- **No directive cap** — the 30-directive limit is removed. Soft warning if a topic file exceeds 100 directives.
- **Reverse source map** — compile output shows which ADRs/guidelines contributed to which topic files.
- **Sentinel generation moved to compile** — `/edikt:compile` now generates missing sentinel blocks inline before compiling. No separate step needed. `/edikt:review-governance` is now pure language quality review + staleness detection.
- `/edikt:review-governance` redesigned — language quality review only. Detects stale sentinels and directs to compile. No longer generates anything.

### Command namespacing

edikt commands are now grouped into namespaces matching the artifacts they touch. Nested namespacing confirmed working in Claude Code.

**New structure:**
- `edikt:adr:new` / `:compile` / `:review` — ADR lifecycle
- `edikt:invariant:new` / `:compile` / `:review` — invariant lifecycle
- `edikt:guideline:new` / `:review` — guideline management
- `edikt:gov:compile` / `:review` / `:rules-update` / `:sync` — governance assembly
- `edikt:sdlc:prd` / `:spec` / `:artifacts` / `:plan` / `:review` / `:drift` / `:audit` — SDLC chain
- `edikt:docs:review` / `:intake` — documentation
- `edikt:capture` — mid-session decision sweep (new command)

**New commands:** `capture`, `guideline:new`, `guideline:review`, `adr:compile`, `adr:review`, `invariant:compile`, `invariant:review`

**Deprecated** (removed in v0.4.0): old flat names (`edikt:adr`, `edikt:compile`, `edikt:spec`, etc.) — each stub tells you the new name.

### Agent governance

All 19 agent templates now include governance frontmatter:

- **`maxTurns`** — 10 for advisory agents, 20 for code-writing agents, 15 for the evaluator.
- **`disallowedTools`** — advisory agents have `Write` and `Edit` disallowed at the platform level.
- **`effort`** — high for architect/security/qa/performance/compliance, medium for backend/frontend/dba/api/sre/docs/pm/data/platform/ux, low for gtm/seo.
- **Agent effort fixes** — `data` was `low` with `disallowedTools: [Write, Edit]` which blocked artifact creation. Fixed to `medium` with write access. `platform`, `compliance`, and `ux` effort levels corrected to match their review depth.
- **`initialPrompt`** — architect, security, and pm auto-load project context when run as main session agents.
- **New `evaluator` agent** — phase-end evaluator that verifies work against acceptance criteria with fresh context. Skeptical by default.

### Hook modernization

- **Conditional `if` field** on PostToolUse (scopes to code files only) and InstructionsLoaded (scopes to rule files only). Avoids spawning hook processes for non-matching files.
- **4 new hooks** — `StopFailure` (logs API errors), `TaskCreated` (tracks plan phase parallelism), `CwdChanged` (monorepo directory detection), `FileChanged` (warns on external governance file modifications).

### Harness improvements

- **Context reset guidance** — at phase boundaries, edikt recommends starting a fresh session. State lives in the plan file.
- **Phase-end evaluation** — evaluator agent checks acceptance criteria with binary PASS/FAIL per criterion before suggesting context reset.
- **Acceptance criteria per phase** — plans now include testable, binary assertions per phase. Specs enforce downstream flow.
- **Conditional evaluation** — `evaluate: true/false` per phase. High-effort phases evaluate by default, low-effort skip.
- **Evaluator tuning** — `docs/architecture/evaluator-tuning.md` tracks false positives/negatives for prompt refinement.
- **Harness assumptions** — `docs/architecture/assumptions.md` documents 6 testable assumptions about model limitations. `/edikt:upgrade` prompts for re-testing.

### Rule pack UX

- **Conflict detection** — `/edikt:rules-update` checks new rule packs against compiled governance before installing.
- **Install preview** — shows what will change (added/changed/removed sections) before applying updates.
- **Override transparency** — `/edikt:doctor` and `/edikt:status` report compiled governance status, sentinel coverage, and rule pack overrides.

### Installer safety

- **`--dry-run`** — preview what the installer would change without writing files.
- **Backup before overwrite** — existing files backed up to `~/.edikt/backups/{timestamp}/` before overwriting.
- **Existing install detection** — reports installed version and confirms before proceeding.

### Headless & CI foundations

- **`--json` output** — compile, drift, audit, doctor, review, and review-governance support `--json` for machine-readable output.
- **Headless mode** — `EDIKT_HEADLESS=1` with `headless-ask.sh` hook auto-answers interactive prompts for CI pipelines.
- **CI guide** — new website guide with GitHub Actions example, recommended settings, and environment variables.
- **Managed settings awareness** — `/edikt:team` detects organization-managed settings (`managed-settings.json`, `managed-settings.d/`).

### UX consistency improvements

- **Standardized completion signals** — all 25 commands end with `✅ {Action}: {identifier}` + `Next:` line.
- **Standardized error messages** — all commands that read config use the same missing-config message.
- **Config guards** — 10 additional commands now guard for missing `.edikt/config.yaml` instead of failing mid-execution.
- **Init rule preview** — step 3b shows a preview of actual rules before generating files, with customization paths taught at the moment of installation.
- **Init reconfigure protection** — content hash comparison detects edited files. Per-file `[1] Overwrite / [2] Keep mine / [3] Show diff` flow instead of silent overwrites.
- **Composite config screen** — SDLC options merged into the single combined rules/agents view. One screen, one confirmation.
- **Concrete init summary** — before/after with stack-specific examples from installed rules and agents.
- **Agent routing standardized** — all commands use `🔀 edikt: routing to {agents}` format.
- **Progress breadcrumbs** — compile, audit, review, drift, and review-governance show `Step N/M:` progress.
- **Numbered confirmation options** — letter-code choices (`[a]/[s]/[k]`) replaced with `[1]/[2]/[3]`.
- **Emoji key** — output conventions table added to CLAUDE.md template.

### Bug fixes

- **Plan ignores spec artifacts when generating phases** — `/edikt:plan` now scans the spec directory for all artifact files (fixtures, test strategy, API contracts, event contracts, migrations) and verifies each has plan coverage. Uncovered fixtures get a seeding phase, uncovered test categories get test tasks, uncovered API endpoints get a warning. A hard gate (step 6c) blocks plan writing if any artifact has no coverage — the user must add phases, defer explicitly, or cancel. Prevents silent failures where artifacts are generated but never consumed.
- **Cross-reference validation in compile and review-governance** — both commands now verify that every `(ref: INV-NNN)` and `(ref: ADR-NNN)` reference points to an actual source document. Fabricated references are stripped before writing.
- **Plan trigger not matching "let's create a plan to fix X"** — added trigger examples with trailing context ("plan to fix these issues", "plan these changes", "plan this work") so Claude matches the plan intent even when the sentence includes what to fix.
- **SessionStart hook errors on compact** — `set -euo pipefail` caused silent non-zero exits when Claude Code fires `SessionStart` after `/compact`. Relaxed to `set -uo pipefail` — the hook already guards every fallible command with `|| true`.
- **Test suite requires pyyaml** — agent and registry tests used `python3 -c "import yaml"` which fails silently when pyyaml isn't installed. Rewrote agent frontmatter checks in pure bash, registry checks to fall back to `yq`, and `assert_valid_yaml` to try `yq` when python3-yaml is unavailable.

### Platform alignment

- **Environment hardening** — `/edikt:team` checks for `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB`. Security guide documents `sandbox.failIfUnavailable`.
- **SendMessage auto-resume** — documented on website for agent resumption.

## v0.1.4 (2026-03-28)

### Brainstorm command

New `/edikt:brainstorm` command — a thinking companion for builders. Open conversation grounded in project context, with specialist agents joining as topics emerge. Converges toward a PRD or SPEC when ready. Use `--fresh` for unconstrained brainstorming that challenges existing decisions. Brainstorm artifacts saved to `docs/brainstorms/`.

### Upgrade version check

`/edikt:upgrade` now checks for newer edikt releases before upgrading the project. If a newer version exists, it shows the install command and stops — ensuring project upgrades always use the latest templates. Skip with `--offline` for air-gapped environments.

## v0.1.3 (2026-03-27)

### Flexible plan input

`/edikt:plan` now accepts any input format — natural language prompts, existing plan names, ticket IDs, SPEC identifiers, or nothing (infers from conversation context). When the intent is ambiguous (natural language or conversation context), edikt offers a choice between a full phased plan (saved to `docs/plans/`) and a quick conversational plan.

- `PLAN-NNN` input: continue from current phase, re-plan remaining phases, or create a sub-plan
- Empty input: infers from current conversation context before asking
- Natural language: offers full vs quick plan disambiguation

## v0.1.2 (2026-03-27)

### Bug fix

- **Installer prompt auto-answered when piped** — `curl | bash` triggered the interactive install mode prompt which got EOF from stdin, flashing the prompt and auto-selecting global. Now detects non-terminal stdin and defaults to global silently. Use `--project` flag for project-local install.

## v0.1.1 (2026-03-27)

### Numbered findings in reviews

All review commands now enumerate findings with IDs (#1, #2, #3...) so users can select which to address by number.

- `/edikt:plan` — pre-flight findings numbered, triage prompt: "Which findings should I address? (e.g., #1, #4 or 'all critical')"
- `/edikt:review` — implementation review findings numbered across all agents
- `/edikt:audit` — security and reliability findings numbered across sections
- `/edikt:drift` — diverged findings include triage prompt
- `/edikt:doctor` — warnings and failures numbered for easy reference

### Natural language triggers for all 24 commands

The CLAUDE.md command table now matches intent, not exact phrases. All 24 commands have natural language triggers (was 14). Each command has an intent label and broader representative examples. "Create me a plan for this ticket", "help me plan this out", "spec this out", "are we on track with the spec", "run a security audit", "check my setup" — all trigger the right command.

### Bug fixes

- **Init hook filename hallucination** — `/edikt:init` now reads the settings template exactly as-is instead of generating hook filenames. Fixes `stop-signals.sh: No such file or directory` error.
- **PostToolUse gofmt error** — `gofmt -w` failures on invalid Go syntax no longer propagate as hook errors.
- **Drift report only saving frontmatter** — `/edikt:drift` now explicitly writes the full report (frontmatter + body), not just the frontmatter.
- **Plan mode guard** — All 8 interactive commands (`init`, `plan`, `prd`, `spec`, `spec-artifacts`, `adr`, `invariant`, `intake`) now detect plan mode and tell you to exit it first, instead of silently skipping the interview.
- **Installer preserves customized commands** — `install.sh` now checks for `<!-- edikt:custom -->` before overwriting, so customized commands survive reinstall.

### spec-artifacts redesign — design blueprints with database type awareness

`/edikt:spec-artifacts` now treats every artifact as a design blueprint: it defines intent and structure, not implementation. Your code is the implementation.

**Database-type-aware data model.** The data model artifact format is now resolved from your database type:

- SQL → `data-model.mmd` (Mermaid ERD with entities, relationships, index comments)
- MongoDB/Firestore → `data-model.schema.yaml` (JSON Schema in YAML)
- DynamoDB/Cassandra → `data-model.md` (access patterns, PK/SK/GSI design)
- Redis/KV stores → `data-model.md` (key schema table with TTL and namespace)
- Mixed stacks → both artifacts, suffixed to avoid collision (`data-model-sql.mmd`, `data-model-kv.md`, etc.)

**Database type resolution — four-priority chain:** spec frontmatter `database_type:` → config `artifacts.database.default_type` → keyword scan of spec content → ask the user. Config is set automatically by `/edikt:init` from code signals.

**Native artifact formats.** API contracts are now OpenAPI 3.0 YAML (`contracts/api.yaml`). Event contracts are AsyncAPI 2.6 YAML (`contracts/events.yaml`). Fixtures are portable YAML (`fixtures.yaml`). Migrations are numbered SQL files (`migrations/001_name.sql`). No more markdown wrappers.

**Migrations are SQL-only.** Document and key-value databases never produce migration files.

**Invariant injection.** Active invariants are loaded from your governance chain, stripped of frontmatter, and injected as structured constraints into every agent prompt. Superseded invariants are excluded. Empty invariant bodies emit a warning.

**Design blueprint header.** Every generated artifact gets a format-appropriate comment header marking it as a blueprint, not implementation code.

**Config contract.** `/edikt:init` now detects database type and migration tool from code signals and writes `artifacts.database.default_type` and `artifacts.sql.migrations.tool` to config. The `artifacts:` block is now part of the standard config schema.

### HTML sentinel migration — CLAUDE.md section boundaries now visible to Claude

Claude Code v2.1.72+ hides `<!-- -->` HTML comments when injecting `CLAUDE.md` into Claude's context. The old `<!-- edikt:start -->` / `<!-- edikt:end -->` sentinels were invisible to Claude, so asking Claude to "edit my CLAUDE.md" could accidentally overwrite edikt's managed section.

New format uses markdown link reference definitions, which survive Claude Code's injection intact:

```
[edikt:start]: # managed by edikt — do not edit this block manually
...
[edikt:end]: #
```

- `/edikt:init` writes the new format on fresh installs and migrates old markers when re-running
- `/edikt:upgrade` detects and migrates old HTML sentinels as part of the upgrade flow
- Both old and new formats are detected for backward compatibility

### Effort frontmatter on all commands

All 24 commands now declare `effort: low | normal | high` in their frontmatter. Claude Code uses this to tune the model's thinking budget per command.

- `low` — `agents`, `context`, `mcp`, `status`, `team`
- `normal` — `adr`, `compile`, `doctor`, `init`, `intake`, `invariant`, `review-governance`, `rules-update`, `session`, `sync`, `upgrade`
- `high` — `audit`, `docs`, `drift`, `plan`, `prd`, `review`, `spec`, `spec-artifacts`

### Init improvements

- **Existing ADR import** — `/edikt:init` now detects existing architecture decisions and offers to import them into edikt's governance structure.
- **Project-local install** — `install.sh --project` installs edikt into the current project (`.claude/commands/`, `.edikt/`) instead of globally. Default is still global.
- **Database detection** — `/edikt:init` detects database type and migration tool from 30+ code signals across Go, Node, Python, Ruby, C#, Elixir, and Rust. Definitive signals (e.g., `prisma/schema.prisma`) auto-configure. Inferred signals (package dependencies) are flagged. Nothing found triggers targeted greenfield questions.

## v0.1.0 (2026-03-23)

### First public release

edikt governs your architecture and compiles your engineering decisions into automatic enforcement. It governs the Agentic SDLC from requirements to verification — closing the gap between what you decided and what gets built.

**Architecture governance & compliance**
- `/edikt:compile` reads accepted ADRs, active invariants, and team guidelines, checks for contradictions, and produces `.claude/rules/governance.md` — directives Claude follows automatically every session
- 20 rule packs (10 base, 4 lang, 6 framework) — correctness guardrails, not opinions. 14-17 instructions per pack (research-validated sweet spot)
- Domain-specific governance checkpoints with pre-action and post-result verification
- Signal detection: stop hook detects architecture decisions mid-session, suggests ADR capture
- Quality gates: configure agents as gates in `.edikt/config.yaml`. Critical findings block progression with logged override
- Pre-push invariant check: violations block the push. Override with `EDIKT_INVARIANT_SKIP=1`

**Agentic SDLC governance**
- Full traceability chain: `/edikt:prd` → `/edikt:spec` → `/edikt:spec-artifacts` → `/edikt:plan` → execute → `/edikt:drift`
- Status-gated transitions: PRD must be accepted before spec, spec before artifacts
- `/edikt:drift` compares implementation against the full chain with confidence-based severity
- CI support: `--output=json` with exit code 1 on diverged findings

**18 specialist agents**
- architect, api, backend, dba, docs, frontend, performance, platform, pm, qa, security, sre, ux, data, mobile, compliance, seo, gtm
- Used in spec review, plan pre-flight, post-implementation review, and audit

**9 lifecycle hooks**
- SessionStart: git-aware briefing with domain classification
- UserPromptSubmit: injects active plan phase into every prompt
- PostToolUse: auto-formats files after edits
- PostCompact: re-injects plan + invariants after context compaction
- Stop: regex-based signal detection for decisions, doc gaps, security
- SubagentStop: logs agent activity, enforces quality gates
- InstructionsLoaded: logs active rule packs
- PreToolUse: validates governance setup
- PreCompact: preserves plan state

**24 commands**
- Governance chain: `init`, `prd`, `spec`, `spec-artifacts`, `plan`, `drift`, `compile`
- Decisions: `adr`, `invariant`
- Review: `review`, `audit`, `review-governance`, `doctor`
- Observability: `status`, `session`, `docs`
- Setup: `context`, `intake`, `upgrade`, `rules-update`, `sync`, `team`, `mcp`, `agents`

**Research**
- 123 eval runs across 2 experiments proving rule compliance mechanism
- First experiment: 15/15 compliance with rules vs 0/15 without on invented conventions
- Second experiment: holds under multi-rule conflict, multi-file sessions, Opus vs Sonnet, adversarial prompts
- Reproducible: `test/experiments/rule-compliance/exp-001-scenarios/` and `test/experiments/rule-compliance/exp-002-scenarios/`

**Website**
- Full documentation at edikt.dev
- Guides: solo engineer, teams, multi-project, greenfield, brownfield, monorepo, security, daily workflow
- Governance section: chain, gates, compile, drift, review-governance

**Zero dependencies**
- Every file is `.md` or `.yaml` — no build step, no runtime, no daemon
- `curl -fsSL https://raw.githubusercontent.com/diktahq/edikt/main/install.sh | bash`
- Claude Code only — uses platform primitives (path-conditional rules, lifecycle hooks, slash commands, specialist agents, quality gates)
