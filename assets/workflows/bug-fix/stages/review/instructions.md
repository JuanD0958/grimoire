Review the change as a careful senior reviewer would.

1. Read the diff of this branch against its base.
2. Check it against rca.md (does it fix the root cause, not just the symptom?) and plan.md: anything missing, or anything extra (scope creep)?
3. Look for bugs, edge cases, security and privacy issues, missing tests, migration risks, and unclear code.
4. Check consistency with the repository's conventions.
5. Write review.md: findings ordered by severity, each with `file:line` and a suggested fix.

Do not fix the findings in this stage.
