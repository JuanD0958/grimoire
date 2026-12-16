Verify that the change does what the ticket asks and breaks nothing.

1. Read context.md (acceptance criteria and any decisions) and implementation.md.
2. Check **each** acceptance criterion, the explicit ones and the confirmed inferred ones, and record the evidence: a test name, a command output, or a `path:line`.
3. Run the repository's tests and linters. Find the commands in the Makefile, the CI config or the contributor guide. Record the exact commands and results. If the repository has no tests or linter, write "none found"; that is not a failure.
4. If a criterion or a check fails, record the failure with its output in verification.md and report it. Never declare success over a failing check. Fix-and-retry belongs to the developer's decision.
5. If confirming a criterion needs shared environments or data you can't reach, open an evidence request with exactly what to check.
6. Write verification.md using the template: a table of check → result → evidence, the commands run, and follow-ups.

## Escalate when it isn't small
If a criterion can't be confirmed without data you can't reach and the evidence request can't answer it, or the failures show the change is larger than the scope confirmed in context.md, stop at a checkpoint and recommend switching to the `software-development` workflow. The recommendation is advisory: switching a task that already started isn't supported yet, so tell the developer they can either continue anyway or stop here and handle the switch outside this workflow. If the developer answers "continue anyway", continue and record that under "Follow-ups".
