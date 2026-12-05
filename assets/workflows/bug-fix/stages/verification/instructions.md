Verify the fix.

1. The original reproduction no longer fails (same steps as rca.md).
2. The regression test failed before the fix and passes now (see implementation.md).
3. Check the blast radius from rca.md: other callers and paths still behave correctly.
4. Run the repository's test suite and linters. Record the commands and results.
5. If confirming the fix needs shared environments (staging data, production logs after deploy), open evidence requests with exactly what to check.
6. Write verification.md: a table of check → pass/fail → evidence, plus any data-repair status and follow-ups.
