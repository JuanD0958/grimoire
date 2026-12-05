Find the root cause systematically. Don't jump to a fix.

1. **Reproduce.** Write exact steps and try them locally. A failing test is best. Record the command and its output. If you can't reproduce it locally, say why, and use evidence requests to get the failing data (logs around the error, the state of the affected records).
2. **Hypotheses.** List the plausible causes (H1, H2, …) in a table: what would be true if it holds, the evidence for and against, and a cheap check to confirm or rule it out.
3. **Checkpoint "hypotheses" (mandatory):** show the table, the evidence requests you intend to open, and your proposed order of checks, then wait for the developer. Do this even if a cheap local check already points to one hypothesis: say so, and let the developer decide whether more evidence is needed (for example, whether production data matches the mechanism).
4. **Narrow down.** Run the cheapest checks first: read the code paths (cite `path:line`), the git history of the area (`git log -L`, blame), local tests and logs. For anything in shared environments (production or staging DB state, logs, metrics), open evidence requests with exact read-only queries, wait for the results, and record what each proves or rules out. Update the table: open / ruled out / confirmed.
5. **Root cause.** When one hypothesis is confirmed, explain the mechanism (trigger → faulty code → symptom), why it wasn't caught (missing test, recent change), and the blast radius (other callers, data already corrupted, other tenants).
6. Fix options with trade-offs, including whether existing data needs repair. Design the regression test: it must fail today and pass after the fix.

Ask for approval only when the root cause is **confirmed by evidence**. If it isn't, say so at a checkpoint and propose the next checks.
The developer approves the root cause in Grimoire before the fix plan can start. Do not change code (writing a reproduction test is fine).
