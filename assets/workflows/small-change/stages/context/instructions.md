Understand a small ticket well enough to change it safely, then confirm scope with the developer. Follow the "Ticket context first" protocol.

1. Read ticket.md, then go deeper with tracker tools if available: linked and parent issues, linked pages, the comment history.
2. Extract, each with its source:
   - the goal, in one or two sentences;
   - acceptance criteria: **explicit** ones verbatim, then **inferred** ones clearly marked as inferred (a typo or config tweak often has none written down);
   - decisions already made in comments.
3. Read the code that bears on the ticket and name the files and functions you expect to change (`path:line`). Run only the existing tests that cover the files you expect to change, to see their state before any change; skip this if they are slow. Do not change code in this stage and do not design a solution beyond naming the likely edit.
4. Write context.md using the template. List anything you couldn't access and any open questions.
5. **Checkpoint "scope":** confirm your understanding, the files you expect to touch and the acceptance criteria with the developer. Update context.md with the answers and record decisions with the date.

## Escalate when it isn't small
Stop at a checkpoint and recommend switching to the `software-development` workflow when any of these is true:
- the change touches many areas or files, or needs a design decision;
- the intent is unclear or the acceptance criteria conflict;
- you need data or access you can't reach (use the evidence protocol first, and escalate if the question stays open).

Say which trigger applied and why. The recommendation is advisory: you can't switch the workflow yourself, and switching a task that already started isn't supported yet. Tell the developer the ticket needs `software-development`, and that they can either continue anyway or stop here and handle the switch outside this workflow. If the developer answers "continue anyway", continue and record that under "Decisions".
