# ADR-0009: Default workflow stage set

- **Status:** Superseded by [ADR-0013](0013-spec-driven-hitl-workflows.md) (2026-12-04)
- **Date:** 2026-12-04

## Decision
`software-development` = `validation → research → planning (approval) → implementation → verification → review → feedback (optional)`, with skills `validate`, `research`, `plan`, `implement-plan`, `verify`, `review`, and `address-feedback`. Each stage maps to exactly one skill.

This merges the main spec's list (validation, research, planning, implementation, review, feedback) with the UI appendix's list (discovery≈research, validation≈verification).
