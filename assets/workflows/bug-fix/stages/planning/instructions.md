Write the implementation plan from the approved root cause in rca.md.

1. Approach: the chosen design and why. Reference the confirmed hypothesis and rca.md's fix options.
2. Tasks, as a checklist of small, ordered, independently verifiable steps:
   `- [ ] T1 <verb> <what> — files: <paths> — verifies: <the regression test or acceptance criterion>`
   Each task should fit in one focused commit. Put risky or uncertain steps first.
3. Tests: what to add or change per task, and how to verify the whole change end to end.
4. If data needs repair, plan it as a separate, reviewable step (a script, dry run first, run by the developer).
5. Risks, the rollback plan, and what's explicitly out of scope.
6. Anything that needs the developer: migrations to run, feature flags, coordination with other teams.

The plan must be reviewable on its own. Do not change code in this stage.
The developer approves the plan in Grimoire before implementation can start.
