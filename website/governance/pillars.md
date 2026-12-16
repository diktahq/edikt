<script setup>
import RuleFlow from '../.vitepress/theme/RuleFlow.vue'
</script>

# Extraction and delivery

**Extraction** turns a decision into a rule you can trace back to its source. **Delivery** puts that rule where an agent can use it. Follow one example from a security policy to a code review.

<RuleFlow />

## Extraction

Write an architecture decision, invariant or guideline in Markdown. Keep each obligation in its own sentence. The extractor saves directives, their strength and supporting excerpts in a sidecar alongside the document.

Check the sidecar against the original. Edikt can detect a missing or ambiguous excerpt, but a matching quote alone cannot tell you whether the rule captures your intent.

## Delivery

Run `/edikt:gov:compile` in Claude Code after changing a decision. How the agent finds a directive depends on its scope.

| When the rule applies | Where it goes |
| --- | --- |
| Every session | The always-loaded core |
| Work on matching files | A topic file with path patterns |
| A specific task | A skill the agent can load on demand |

With [Codex support](/what-is-edikt#codex-support) enabled, compile also writes instructions in `AGENTS.md` and skills under `.agents/skills/`. The agent follows the topic references in those instructions.

## What happens during an edit?

A project rule such as “never log access tokens” guides the agent. Review can flag a violation in the diff. The rule itself does not block a write.

Managed files have separate protection. With interactive Codex hooks enabled, an attempted patch to a protected region can be blocked. A shell write can still succeed, and the next session can report the change.

## Where to go next

- [How Governance Compiles](/governance/compile) — the extraction pipeline in detail.
- [Sidecar Architecture](/governance/sidecar) — what a directive record contains.
- [Architecture Decisions](/governance/architecture-decisions), [Invariant Records](/governance/invariant-records), [Guidelines](/governance/guidelines) — the three kinds of artifact and when to write each.
