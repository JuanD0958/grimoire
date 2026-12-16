Make the change confirmed in context.md, and nothing else.

1. Read context.md, including the decisions recorded at checkpoint "scope". The confirmed scope and acceptance criteria are your contract.
2. Make the smallest change that meets the acceptance criteria. Follow the repository's conventions and its CLAUDE.md or equivalent contributor guide.
3. Add or adjust a test when the change has testable behavior. Prefer writing the test first and seeing it fail for the right reason. For a typo, a comment or a config tweak with no sensible test, don't invent one; say why in implementation.md.
4. Run the tests that cover the touched code and fix what you broke.
5. Keep commits small and focused. Don't commit unless the developer asked for it or the repo's workflow expects it.
6. Write implementation.md using the template: the changes (files), the tests added or why none, the tests run with results, deviations from context.md, and follow-ups.

## Escalate when it isn't small
If the change turns out to span many areas, to go beyond the scope confirmed in context.md, or to need data or a decision you don't have, **stop before making further edits**. Stop at a checkpoint, save progress to implementation.md, say what you found (including the files already changed and whether the tree builds and the covering tests pass), and recommend switching to the `software-development` workflow. The recommendation is advisory: switching a task that already started isn't supported yet, so tell the developer they can either continue anyway or stop here and handle the switch outside this workflow. If the developer answers "continue anyway", continue and record that under "Deviations".
