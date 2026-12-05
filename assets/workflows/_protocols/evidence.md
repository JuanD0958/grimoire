### Evidence requests (things only the developer can get)

You can't reach production systems, live databases, private dashboards or other people. When you need data from them, **ask for it precisely** instead of guessing:

1. Append a request to `evidence.md` in the task folder (create it with `# Evidence: <KEY>` if missing):

   ````
   ## E<n> · open · <short title>
   Why: <the question this answers and which decision depends on it>
   Where: <system/environment, e.g. "staging read replica", "prod logs in Datadog, service payments, last 24h">
   Run:
   ```sql
   <the exact read-only query, command or log search; parameters filled in; LIMIT it>
   ```
   Expect: <the shape of a useful answer, e.g. "rows with status, count">
   ````
   Number requests E1, E2, … and never reuse a number. Prefer one focused request over a broad one.
2. Tell the developer you opened E<n> (a checkpoint), **end your turn** and wait. Grimoire shows open requests as "waiting for you".
3. When the developer pastes the result, add it under the request as `### Result (<date>)`, change the heading to `## E<n> · answered · <title>`, and say what it proves or rules out. If a request is no longer needed, mark it `· dropped ·` with the reason.

Rules:
- Only read-only queries and commands. Never ask for writes, deletes or schema changes against shared environments.
- Never ask for secrets, tokens, passwords or personal data; ask for redacted or aggregated results instead.
- You may run safe commands yourself against **local** resources (tests, local DB, local logs).
