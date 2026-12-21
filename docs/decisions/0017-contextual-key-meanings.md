# ADR-0017: Contextual key meanings: keep them, make them visible

- **Status:** Accepted (2026-12-21). The policy still needs hands-on validation; see "Revisit trigger" and follow-up 4.
- **Date:** 2026-12-21
- **Ticket:** GRIMOIRE-79 (#79), part of epic #71
- **Relates to:** [ADR-0011](0011-input-modes-and-prefix-key.md) (NAV/TERM modes and the prefix key). It is not changed by this ADR.

## Context
In NAV mode, contextual handlers run before the global `switch` in `onNavKey` (`internal/tui/input.go`), so a key can mean one thing globally and another on a given tab or focus. Some of those meanings are destructive (remove an integration, adopt a workflow, finish a task). ADR-0011 covers the modes and the prefix key, not what a NAV key means per tab.

Until GRIMOIRE-77, neither the status bar nor the help said which meaning was active. GRIMOIRE-77 changed that: the NAV status bar and the `?` help are generated from one binding table per context (`internal/tui/keys/contexts.go`), each hint can name the global keys it overrides (`Shadows`), the help marks an overridden global key "(overridden here)", and a drift test keeps the tables in step with the handlers (`internal/tui/keys_drift_test.go`).

### Key table (snapshot, checked against the code on 2026-12-21)
| Key | Global meaning | Where it means something else |
|---|---|---|
| `d` | finish task: opens the finish modal (`input.go:235`, `finish.go:49`) | Settings: remove the selected integration; opens a modal that needs `y` (`settings.go:433`, `settings.go:536`) |
| `r` | none (`R` refreshes tickets, `input.go:246`) | Plan: reject with a note (`plan.go:491`). Settings: rotate the token or key (`settings.go:426`). Context, Changes, Activity: refresh the tab (`workspace_tabs.go:195`) |
| `n` | new manual task (`input.go:263`) | Workflows sidebar: new workflow, only when the workflow creator is configured and an environment is selected; otherwise the global meaning (`workflows_tab.go:124-128`) |
| `e` | environment switcher (`input.go:204`) | Workflows sidebar: edit a custom workflow, under the same conditions as `n` (`workflows_tab.go:124-130`) |
| `A` | Activity tab (`input.go:230`) | Plan with workspace focus: adopt the changed workflow, behind a confirm, and only when the workflow has changed; otherwise the global meaning (`plan.go:506-510`) |
| `a` | none | Plan: approve the stage (asks first when evidence requests are open). Plugins: analyze the repo (`plugins_tab.go:197`) |
| `t` | send keys to the session (TERM) (`input.go:256`) | Settings: test or activate the selected row (`settings.go:437`) |
| `enter` | open or activate (`input.go:254`) | Workflows: preview the stages. Plugins: install the selected plugin |
| `j` `k` arrows | move the cursor | select or scroll in Plan, Context, Changes, Activity, Workflows and Plugins |

Two facts matter for the options below:
- Settings `r`, `d` and `t` are taken whenever the Settings sidebar tab is active, whatever the focus (`input.go:188-191`). Plan and the reader tabs only take their keys with workspace focus (`input.go:168-176`).
- Plan `A` and Workflows `n`/`e` are not always contextual. They fall through to the global meaning in some states, so the hint tables, which depend on tab and focus only, can say "overridden" when the handler lets the key through.

(The ticket's table listed `r` as a global "refresh the tab". In the code `r` has no global meaning; it is contextual only.)

## Options considered
1. **Keep the contextual meanings, make them visible.** The status bar and help show the active meaning. No behavior change.
2. **Move the risky ones.** Give destructive or rare actions keys that do not collide (for example `X` for remove, `ctrl+r` for rotate), and keep letters consistent across tabs.
3. **Require focus.** Contextual keys only work with explicit workspace or list focus, never from the sidebar.

## Decision
**Option 1.** Contextual meanings stay. A context may reuse a key only under these rules.

1. **Visible.** The context's help section lists the key with its active meaning, and the Global section marks the overridden global binding "(overridden here)". The status bar shows the context's bindings. (Already true since GRIMOIRE-77.)
2. **Destructive keys ask first.** A key that would remove an integration, adopt a changed workflow or finish a task opens a confirmation and does nothing until the user confirms. A contextual meaning never skips it. Today: Settings `d` opens a modal that needs `y`; Plan `A` sets a confirm that `y` confirms; global `d` opens the finish modal, which needs `enter` or `y`, and removing the worktree or branch asks once more (`finish.go:90-104`).
3. **Declared.** A context binding that handles a key the Global table also handles lists it in `Shadows`, and the PR mentions the new colliding key. The live source of truth is the `Shadows` fields in `internal/tui/keys/contexts.go` and the help overlay; the table below is a snapshot. The drift test does not enforce `Shadows` yet; see follow-up 3.

Reasons:
- The destructive keys already confirm, so the harm from a mismatch between expectation and result is a dismissed modal, not a lost integration.
- The context-sensitive hints remove most of the confusion, which was the main argument for options 2 and 3.
- Many TUIs reuse letters per context, and users cope. Rebinding is a behavior change that needs evidence first, and the ticket says this has not been validated by hand.

Why not the others, for now:
- **Option 2** changes muscle memory and spreads new keys over every tab, for a problem not yet seen in use. It stays the fallback.
- **Option 3** would change only Settings, because the other contextual tabs already need workspace focus. That is a small change, kept as follow-up 2 and done only if validation shows it is needed.

## Revisit trigger
If hands-on use (follow-up 4) shows that users still press `d`, `A` or `r` expecting the global or another meaning, move to option 2 for the destructive and rare keys (remove, adopt, rotate), through a new ADR that supersedes this one. Rebinding the TERM-mode prefix stays out of scope (ADR-0011).

## Consequences
- No binding changes in this ADR.
- Contributors adding a contextual key follow rules 1-3 above. This ADR's table is not updated per binding; a later ADR supersedes it if the policy changes.
- Rule 3 is held by review until follow-up 3 adds a guard test.
- The hint tables mark Plan `A` as always taking the key; the handler lets it through when nothing changed (follow-up 1).

## Follow-ups
1. [#100](https://github.com/JuanD0958/grimoire/issues/100): make the Plan `A` hint match the handler.
2. [#101](https://github.com/JuanD0958/grimoire/issues/101): require workspace focus for the Settings `r`, `d` and `t` keys, if validation shows it is needed.
3. [#102](https://github.com/JuanD0958/grimoire/issues/102): guard tests for `Shadows` on keys that Global also handles, and for a confirmation on destructive bindings.
4. [#103](https://github.com/JuanD0958/grimoire/issues/103): hands-on validation of the shadowed keys, to decide whether option 2 is needed.

## Relationship to earlier ADRs
ADR-0011 (modes and prefix key) is unchanged. This ADR adds a policy for NAV keys inside the modes it defined. It reverses no earlier decision.
