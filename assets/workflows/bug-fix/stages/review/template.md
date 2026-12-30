# Review: {{KEY}}

Verdict: approve | changes-requested
Reviewed: <base>..<HEAD sha> (+N uncommitted)

## Findings
| Id | Severity | Confidence | file:line | Problem | Fix |
|---|---|---|---|---|---|
| F1 | blocker | 90 | path/to/file.go:42 | what is wrong and why | what to change |

N findings dropped below 80 (low confidence, style-only, unverifiable or over the cap of 10)

## RCA mechanism coverage
| Check | Result | Evidence |
|---|---|---|
| The fix addresses the mechanism in rca.md, not the symptom | yes / no | file:line |
| The regression test asserts that mechanism | yes / no | test name |
| Blast radius: other callers of the changed code are covered | yes / no | file:line |

Data repair: done | planned | not needed

## Verification gaps
(a missing or failing verification.md, brief reviewers that did not run, checks nobody ran)

## Changelog
