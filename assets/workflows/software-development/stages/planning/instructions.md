Write the implementation plan from the approved spec.md (and context.md).

1. Approach: the chosen design and why. Reference spec requirement ids (R1, R2…).
2. Tasks, as a checklist of small, ordered, independently verifiable steps:
   `- [ ] T1 <verb> <what> — files: <paths> — verifies: <scenario ids, e.g. R1.S1>`
   Each task should fit in one focused commit. Put risky or uncertain steps first.
3. Tests: what to add or change per task, and how to verify the whole change end to end.
4. Risks, the rollback plan, and what's explicitly out of scope.
5. Anything that needs the developer: migrations to run, feature flags, coordination with other teams.

The plan must be reviewable on its own. Do not change code in this stage.
The developer approves the plan in Grimoire before implementation can start.
