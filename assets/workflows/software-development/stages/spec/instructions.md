Write a spec for the change, in the spirit of OpenSpec: what must be true when it's done, not how to build it.

1. Investigate the code paths the change touches (cite `path:line`), so the spec is grounded in how the system works today.
2. **Checkpoint "requirements":** list the requirements you intend to write (one line each) and the open questions. Wait for the developer.
3. Write each requirement as `### Requirement: <name>` with one `SHALL` sentence, then scenarios:
   `#### Scenario: <name>` with **WHEN** <condition> / **THEN** <observable result>. Cover the happy path, errors and limits.
4. Edge cases: empty and maximum inputs, concurrency, retries/idempotency, permissions, time zones, partial failures, backwards compatibility.
5. Impacts: the data model (new or changed fields, migrations and backfill), APIs and contracts, configuration, performance, security and privacy, observability.
6. Open architectural questions: for each, give the options with trade-offs and your recommendation. Use the evidence protocol for data you need (for example, production volumes).
7. Non-goals and assumptions.

Requirement ids (R1, R2, …) and scenario ids (R1.S1, …) are referenced by plan.md and verification.md, so keep them stable.
The spec must have no unresolved "must decide" questions when you ask for approval. The developer approves it in Grimoire before planning can start.
Do not change code.
