---
name: review
description: "Review the current changes against the project's governance rules"
effort: high
allowed-tools:
  - Read
  - Write
  - Bash
  - Agent
tier_2_dependency: "edikt review"
on_absent: refuse-and-direct-user
---

# edikt:review

Run an explicit governance review. Arguments: `--trigger <on-request|pre-pr|phase-end|coordinator-step>`,
`--worktree <path> --lane <id>`, optional `--model <id>`, or `--waive F<n>`.
The lane defaults to `local`. Do not guess a model; omit it when unmeasured.

If `--waive F<n>` is given, print `edikt review waive F<n>` for the owner's
terminal and run nothing. When a worktree and lane were given, print
`edikt review waive F<n> --worktree <path> --lane <id>` instead, with those
values. The owner supplies the reason in their terminal. This command never
executes waive or set-mode.

Check that `edikt` is on PATH. If absent, refuse and direct the user to install:
`curl -fsSL https://github.com/diktahq/edikt/releases/download/v1.0.0/install.sh | bash`.
A binary that lacks the review verb is also not reviewed; direct the user to
upgrade their install. Never substitute a different reviewer or infer clean.

## Prepare and dispatch

From the governance checkout, run prepare with the requested flags, omitting
optional flags that were not supplied:

```bash
EDIKT_INVOKER=/edikt:review edikt review prepare --trigger <trigger> --worktree <path> --lane <id>
```

Consume only the exit code and show the output verbatim. The stable run path is
`<governance root>/.edikt/state/review/run/<lane>`; never parse printed output
into a command. The governance root is the checkout containing the shared Git
common directory, even when the diff is in another registered worktree.

On **10**, dispatch the Agent tool with `subagent_type: edikt-reviewer`:
"read <run>/README.md and every part; return only the verdict JSON".
If a dispatch fails with `Agent type '<slug>' not found` but
`.claude/agents/<slug>.md` exists, use the fallback in
`commands/_shared-agent-routing.md` § "Fallback: agent installed this session".
Here `<slug>` is `edikt-reviewer`. If the definition is absent, show the reason,
report not reviewed and direct the user to `/edikt:upgrade`.

Save the reply with the Write tool to `<run>/verdict.json`. Never interpolate
model output into a shell command. Then record from the governance checkout:

```bash
EDIKT_INVOKER=/edikt:review edikt review record --lane <id>
```

Append `--model <id>` only when that measured identifier was supplied. Show
record's output verbatim. Handle prepare's terminal codes and record's codes:

- **0**: continue; report the binary's outcome (clean, off or surfaced).
- **20**: fix the findings or fill `<run>/responses.txt`, then review again.
- **21**: show the reason verbatim; report not reviewed and wait for the user.
- **22**: stop and show the user the escalated findings and responses.
- **23**: nothing to review; continue.
- **24**: reviewed, no grounded findings; do not loop and do not call it clean.
- **Any other code** (including 10 from record): not reviewed; show the reason
  and wait for the user. Never count an unrecognised result as success.

## Coordinator procedure

After a lane's commit moves, invoke `/edikt:review --worktree <path> --lane <id>`
from the governance checkout, using `--trigger coordinator-step`. Pass the
worktree and lane unchanged to prepare and use the same lane for record.
On 20, feed the findings into the next lane prompt and fill responses.txt;
review again after the fixes. On 24, record the reason without calling the lane
clean. On 22, stop and ask the human to settle the remaining findings. The
owner's terminal command above retains both worktree and lane when supplied.

Journey 3 alone uses `review.loop` when both worktree and lane were supplied;
the launcher uses it when `--lane` was supplied. Otherwise `review.mode` applies.
Absent loop follows mode; explicit loop wins. Base config and terminal-only
owner state govern, never a working-tree or HEAD edit. On loop off the binary
records `loop review off` in `.edikt/state/review/lanes/<lane>.json`; copy that
outcome into the coordinator's lane record. Never count off as lane reviewed or clean.

Use `GOVERNANCE REVIEW` as the report heading.
End with `Next: <next action required by the exit code above>`.
