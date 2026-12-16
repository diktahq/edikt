# Review mode interview

Used by init, and by upgrade when the project has no `review` block. Run once
per invocation, even when upgrade has nothing else to update. Read-only detection
pre-selects an answer; it never supplies the owner's answer. Make no model call.

Run this detection from the project root. Output names each observed signal;
missing signals mean `not detected`, never `no`. Paths from config are data:
validate configured paths before reading them, following the existing config
path allowlist. Supplement the plan signal below from a valid `paths.plans`
when it differs from the conventional paths.

```bash
human=standard
loop=off
signal() { printf '%s: %s\n' "${1}" "${2}"; }
if [ -d .codex ]; then signal 'Codex directory' detected; loop=standard; else signal 'Codex directory' 'not detected'; fi
if [ -f AGENTS.md ] && rg -q '^\[edikt:agents:start\]: #' AGENTS.md; then signal 'Generated AGENTS.md' detected; loop=standard; else signal 'Generated AGENTS.md' 'not detected'; fi
if [ -f .edikt/config.yaml ] && rg -q '^(codex:|codex\.[A-Za-z_]+:)' .edikt/config.yaml; then signal 'Codex config keys' detected; loop=standard; else signal 'Codex config keys' 'not detected'; fi
if rg -q --glob '*.sh' --glob '*.py' --glob '!test/**' --glob '!templates/**' '(codex exec|claude -p)' scripts .loop 2>/dev/null; then signal 'Coordinator runner' detected; loop=standard; else signal 'Coordinator runner' 'not detected'; fi
if [ "$(git worktree list --porcelain 2>/dev/null | rg -c '^branch refs/heads/(loop[-/]|.*[-/]loop[-/])' || true)" -ge 2 ] 2>/dev/null; then signal 'Linked loop worktrees' detected; loop=standard; else signal 'Linked loop worktrees' 'not detected'; fi
if rg -q --glob '*criteria.yaml' '^phases:' docs/plans docs/internal/plans 2>/dev/null; then signal 'Plan phases with criteria' detected; loop=standard; else signal 'Plan phases with criteria' 'not detected'; fi
if git grep -q -e 'review-launch.sh' -e 'edikt review' HEAD -- .github/workflows 2>/dev/null; then signal 'Committed review CI' detected; human=standard; else signal 'Committed review CI' 'not detected'; fi
if git ls-files | rg -qi '(^|/)(pull_request_template\.md|PULL_REQUEST_TEMPLATE/)'; then signal 'PR templates' detected; human=standard; else signal 'PR templates' 'not detected'; fi
if [ "$(git log --format='%aE' 2>/dev/null | sort -u | wc -l | tr -d ' ')" -gt 1 ]; then signal 'Multiple committers' detected; human=standard; else signal 'Multiple committers' 'not detected'; fi
printf 'Recommended human mode: %s\nRecommended loop mode: %s\n' "$human" "$loop"
```

Show the named signals to the owner. Ask these two plain-language questions
once each, with `standard` and `off` as choices. Pre-select `standard` for
`review.mode` even when no signals are detected; pre-select `off` for
`review.loop` unless a named loop signal recommends `standard`:

1. “Review changes when people request it, at phase end and in CI? Standard
   sends binding findings back for fixes; off skips review.” (`review.mode`)
2. “Review each agent worktree lane before the next loop round? Standard costs
   about 34k invariant tokens per round; off skips loop review.” (`review.loop`)

Only an explicit owner-confirmed answer authorizes a config write. A pre-selected
answer, elapsed time, detection output, or an agent's own choice is not confirmation.
After both answers are confirmed, write exactly those values to `review.mode`
and `review.loop` in the version-controlled `.edikt/config.yaml`, preserving
other keys. The values take effect after reaching the diff base; do not commit
on the owner's behalf or call set-mode. Keep the existing rounds and budget.

If either answer is unavailable, cancelled, or unanswered (including unattended
sessions), write neither review key; omit the review block from init's generated
config and leave upgrade's config unchanged. Print exactly one line:
“Review interview unanswered; no review settings written; loop follows review.mode.”
Never enable the loop route from detection alone. Offer review CI separately;
install it only on an explicit answer, never as a consequence of a recommendation.
