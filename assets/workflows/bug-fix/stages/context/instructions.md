Gather the full ticket context before any analysis. Follow the "Ticket context first" protocol.

1. Read ticket.md, then go deeper with tracker tools if available: linked and parent issues, linked spec/design pages, the comment history.
2. Extract, each with its source (ticket, comment by X, page Y):
   - the goal, in two or three sentences;
   - the symptom: expected vs. actual behavior, error messages, affected users, environments, versions and since when;
   - acceptance criteria for the fix: **explicit** ones verbatim, then **inferred** ones clearly marked;
   - decisions already made in comments or specs;
   - related work: linked issues and their status.
3. Skim the codebase only enough to name the areas involved (no deep analysis yet).
4. Write context.md, including "Couldn't access" and "Open questions".
5. **Checkpoint "context":** summarize and ask your open questions. Update context.md with the answers.

Do not change code, and don't propose solutions yet.
