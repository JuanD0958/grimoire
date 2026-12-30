# ADR-0019: Per-stage model through the skill frontmatter

- **Status:** Accepted (2026-12-30)
- **Date:** 2026-12-30
- **Ticket:** GRIMOIRE-20 (#20), part of epic #129
- **Relates to:** [ADR-0005](0005-skills-via-generated-plugin.md) and [ADR-0014](0014-skills-plugin-per-workflow.md) (stages are generated as skills), [ADR-0015](0015-living-specs.md) (the archive merge needs a mid-tier-or-better model)

## Context
The only model control was global: `runtime.claude.extra_args` (for example `["--model", "sonnet"]`), fixed when a session starts and applied to every stage. Stages differ in what a mistake costs: an error in a plan or a review verify pass carries into everything after it, while most stages are fine on the user's default.

A session spans many stages in one conversation, so a launch flag cannot vary per stage. The ticket named three candidates: a `model` in the generated skill's frontmatter, running the stage as a subagent, and sending a model-switch command into the session.

## Spike (2026-12-29 and 2026-12-30, Claude Code 2.1.326)
Session started with `--model sonnet`; models read from `message.model` in the stream output and in the session transcript (interactive runs in a PTY, the way Grimoire runs sessions). Details are in the task folder, `GRIMOIRE-20/spike.md`.

| Case | Result |
|---|---|
| Type `/plugin:skill` for a skill with `model: haiku` | that turn ran on Haiku (headless and interactive) |
| Same, skill without `model:` | session model |
| Next prompt in the same process | back on the session model |
| Claude runs the skill itself with the Skill tool | `model:` ignored, session model |
| Skill with an invalid name as its model | API 400 "Invalid model name", the session stays usable |
| `claude-opus-5-6`, `claude-sonnet-5-6` | no error; the session ran `claude-sonnet-5-5` (silent substitution, cause not determined) |
| Aliases `haiku`, `sonnet`, `opus` | resolved to the current Haiku, Sonnet and Opus |
| Subagent started with a per-call `model` | ran on that model |
| Subagent started without one | ran on the model of the turn that launched it (the stage model when the skill sets one), not on the session model |

## Decision
1. **Mechanism:** an optional `model` in `stage.yaml`, an optional default `model` in `workflow.yaml`, and `overrides.model` and `overrides.stages.<id>.model` for repo overrides. The effective workflow resolves one model per stage: the stage's own `model`, else the workflow default, else none. Provenance is tracked per stage (`<stage>.model`).
2. **Application:** the generated `SKILL.md` of a stage that has a model gets one frontmatter line, `model: <value>`. Stages without a model, and workflows without any model, generate byte-identical files and keep their hash.
3. **Precedence at run time:** stage model, else workflow default, else the user's `extra_args --model`, else the runtime default.
4. **Shape only:** the domain holds the model as an opaque token matching `^[a-z0-9][a-z0-9._\[\]-]{0,63}$` (an alias such as `opus`, or an id such as `opus-5-5` or `opus[1m]`). Grimoire does not check that a model exists. The schemas say only `type: string` with `minLength: 1`, so a non-empty bad value is the lint rule `invalid-model` and not a generic `schema` finding, and an empty string (which the shape check cannot tell from an absent key) is a `schema` finding. An empty override value is refused when overrides are applied. A top-level `model` in a workflow that uses `extends` is rejected, because it would be ignored; the repo uses `overrides.model`.
5. **Layering:** only `internal/adapters/claude` turns the value into frontmatter. Domain, TUI and tests outside that adapter contain no runtime name.
6. **Built-ins** adopt models in `planning` and `review` of `software-development` and `bug-fix` (alias `opus`), and the `review` text names a model for each reviewer (`opus` for bugs and edge cases, `sonnet` for spec compliance or root cause and for conventions and tests, `haiku` for security and privacy, with a checklist brief). Every reviewer must name its model, because a subagent without one inherits the stage's model. Built-ins use aliases, never pinned ids. All other stages and workflows keep the session model.

## Limits (these are part of the decision)
- A stage model applies to the turn started by typing the stage command (`/grimoire:<skill>`, which is what the Plan tab does). Replies in the same stage return to the session model: the model does not carry over to the next turn. The developer steers the conversation after the first turn (for example with `/model`).
- It is ignored if the agent runs the skill itself with the Skill tool.
- A subagent started without a model inherits the model of the turn that launched it. A stage on `opus` therefore makes every unnamed subagent run on `opus`.
- Grimoire does not check that a model exists. The runtime may reject an unknown id (HTTP 400) or substitute another model without an error. Use aliases.
- A running session keeps the skill it was launched with; a changed model reaches the next launch, because the plugin is regenerated at launch.
- To check which model ran: read `message.model` in the session transcript, and for subagents the files under the session's `subagents/` folder (each has its own `message.model`). Transcript saving must be on. The views show the requested model, not the one that ran.

## Consequences
- The feature is additive: no migration, and workflows without a model are unchanged.
- Existing tasks on the two changed built-ins see "Workflow changed" (the hash changes); homes get the new text through `U`.
- No runtime detection of a missing or substituted model, and no per-stage effort or multi-turn model holding. These are follow-ups.
- Candidates not taken: running the stage as a subagent (it breaks the checkpoint dialogue in the main conversation) and sending a model-switch command (fragile).

## Revisit trigger
Revisit if the runtime stops honoring `model:` in plugin skill frontmatter, if the model starts to apply to the whole stage, or if measurements (#128) show the per-stage choices do not pay off.
