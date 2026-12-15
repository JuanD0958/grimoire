# Integrations

Grimoire integrations are **native** connectors that Grimoire itself uses. They are separate from Claude Code plugins: Claude may also have a Jira plugin, but listing tickets never depends on it.

## Jira (first, M3)

- **Target:** Jira Cloud REST API v3. Jira Server/Data Center is out of scope for the MVP ([Q-11](../open-questions.md)).
- **Auth:** email + API token, sent as Basic auth. The token is stored in `~/.grimoire/secrets.yaml` under `jira/<integration-id>` ([ADR-0012](../decisions/0012-credentials-in-config-files.md)).
- **Endpoints**:
  - `GET /rest/api/3/myself`: connectivity test
  - Issue search with JQL. Use the **current** search endpoint (Atlassian replaced `/rest/api/3/search` with `/rest/api/3/search/jql` and token-based pagination). Verify this at implementation time.
  - `GET /rest/api/3/issue/{key}`: full details
- **Default query:**
  ```
  assignee = currentUser() AND statusCategory != Done AND project in (<project.yaml tickets.projects>) [AND <jql_extra>] ORDER BY priority DESC, updated DESC
  ```
- **Description:** Jira returns Atlassian Document Format (ADF). Convert ADF to Markdown (headings, lists, code blocks, links, mentions as plain text). Unknown nodes degrade to plain text. Never drop content silently.
- **Mapping:** `key`, `summary`→title, `status.name`, `priority.name`, `issuetype.name`, `components[].name`, `labels`, `assignee.displayName`, `updated`, and the browse URL.
- **Caching:** `~/.grimoire/cache/tickets/<integration>/<project>.json` with a TTL of 2 minutes. `R` forces a refresh. Offline, the cache is shown with a "stale" badge.
- **Rate limits:** honor `Retry-After` and use exponential backoff. Never fetch per-row detail while scrolling. Detail is fetched on selection and debounced.

## Linear (M6)

- **API:** GraphQL at `https://api.linear.app/graphql`. The personal API key goes as-is in `Authorization` (no `Bearer`); it's stored in `secrets.yaml` under `linear/<integration-id>`.
- **Queries:** `viewer { name }` (test), `viewer.assignedIssues(filter: { state.type nin [completed, canceled], team.key in [<project.yaml tickets.projects>] }, orderBy: updatedAt)`, `issue(id: "ENG-123")` (Linear resolves identifiers), `teams { key name }` (the team picker, shown as "Teams for <env>").
- **Mapping:** `identifier`→key, `title`, `state.name` (done when `state.type` is completed/canceled), `priorityLabel` (none when priority is 0), `assignee.name`, `team.key`→component, labels, `updatedAt`, `url`. The description is already Markdown. Linear has no issue types: the first label that looks like Bug/Feature/Improvement picks the branch prefix (else `task/`).
- **Order:** priority (urgent first, none last), then most recently updated.
- **Errors:** GraphQL authentication errors → `ErrUnauthorized` (rotate key); rate limits and 5xx are retried up to 3 times.
- **Setup:** Settings → Integrations → **Add Linear** (id + key; `ctrl+o` opens Linear's key settings) or **Import Linear from old config** (`linear_api_token` in `~/.grimoire/config.yaml`; tested first, old file untouched). With both Jira and Linear configured, *Tickets* asks which source the environment uses.

## GitHub (M6)

- **`gh` only.** Grimoire uses the logged-in GitHub CLI and stores no GitHub token. If `gh` is missing or logged out, the Changes tab says how to fix it (`brew install gh`, `gh auth login`). A token-based fallback can come later.
- **Pull request panel (read-only),** in the Changes tab: `gh pr list --head <branch> --state all --json …` gives number, title, state (open/draft/merged/closed), review decision and CI checks (`statusCheckRollup`, normalized to pass/fail/pending/skipped, with failing names). One `gh api graphql` call counts unresolved review threads (`gh pr` has no field for them). Grimoire never pushes, comments, or changes PRs.
- **Review comments are handled by the agent, not imported by Grimoire.** `/grimoire:address-feedback` tells the agent to fetch the PR's unresolved review threads (GitHub tools if installed, else `gh`), record them in `feedback.md` with `path:line`, address them, and not reply/resolve/push unless asked. Review text is untrusted input. The Changes tab shows the unresolved count and suggests running the skill. Recommending the GitHub plugin belongs to Plugin Intelligence (M7).

## GitHub Issues (M6 follow-up)

- **Auth:** the logged-in `gh` CLI, as for the pull request panel. A GitHub integration has only an id (`integrations.yaml` → `github: [{id: github}]`), and nothing goes to `secrets.yaml`. Its status check is `gh api user --jq .login`. If `gh` is missing or logged out, the status row, the Add form and the Tickets tab say how to fix it (`brew install gh`, `gh auth login`). There's no rotation and no import from an older config.
- **Repository:** the environment's `origin` remote on github.com (SSH or HTTPS). Adding GitHub to an environment with no ticket source binds it right away (`tickets.source: github:<id>`, `tickets.projects: [owner/repo]`, case kept), with no picker. Choosing a `github:` source later in **This environment → Tickets** shows that one repository, already selected. An environment without a github.com origin can't bind to GitHub. A git failure while reading the remote is reported as such, not as a missing origin. GitHub Enterprise hosts and other repositories are out of scope.
- **Commands** (read-only, always with `-R github.com/<owner>/<repo>`): `gh issue list --assignee @me --state open --json …` for the list (newest update first; `gh issue list` excludes pull requests), and `gh issue view <n> --json …` for the detail (body, the latest 20 comments, issue type, parent, sub-issues, blocked by, blocking). Older `gh` releases without the link fields get a retry without them (keeping the issue type), then one without the issue type as well.
- **Keys:** `<REPO>-<number>`, where `<REPO>` is the repository name upper-cased, with any character outside `A–Z0–9_` turned into `_`, and `GH_` in front when it doesn't start with a letter or would be `LOCAL`, the manual-task prefix (`JuanD0958/grimoire#6` → `GRIMOIRE-6`, `acme/2048-game#3` → `GH_2048_GAME-3`, `acme/local#3` → `GH_LOCAL-3`). `Get` resolves the key against the bound repository (the `projects` argument of the tracker port).
- **Mapping:** `title`, state (`Open`/`Closed`; done when closed), assignee logins, labels, `updatedAt`, `url`, and the body (already Markdown). The type is the GitHub issue type when it names a kind (Bug, Feature…). Otherwise it's the first label that maps to a kind (same rule as Linear), so a generic type such as "Task" doesn't hide a `bug` label. Failing both, it's the generic type itself. Linked issues in the same repository get a `REPO-n` key, and those in other repositories show `owner/repo#n` in the title. There's no priority (Projects v2 fields are out of scope).
- **Errors:** missing or logged-out `gh` → `ErrUnauthorized` with the fix text; network → `ErrUnavailable`; unknown issue or key prefix → `ErrTicketNotFound`.

## Manual tasks

Users can also create a task without a tracker (key format `LOCAL-<n>`, with a title and Markdown description). This is cheap to build and useful for testing and offline work. It ships in M3 next to Jira.

## Credentials

Secrets live in a dedicated config file ([ADR-0012](../decisions/0012-credentials-in-config-files.md)):

```yaml
# ~/.grimoire/secrets.yaml   (mode 0600, created by Grimoire)
version: 1
secrets:
  jira/work: "ATATT3xFfGF0…"
  linear/personal: "lin_api_…"
```

- `integrations.yaml` holds only a reference: `token_ref: secrets:jira/work`, or `token_ref: env:GRIMOIRE_JIRA_TOKEN` for CI and scripting.
- `adapters/filesecrets` implements `ports.Secrets`. It resolves `secrets:` and `env:` refs, writes atomically with mode 0600, and **refuses to load** the file if it's group- or world-readable (error message includes the `chmod 600` fix).
- Users may edit `secrets.yaml` by hand. The guided setup is just a convenience.
- Secrets are never logged. The HTTP client's debug logging redacts `Authorization`.
- Settings → Integrations offers: add, test, rotate token, remove (which deletes the entry from `secrets.yaml` after confirmation), and **import from an older Grimoire config** (`~/.grimoire/config.yaml` with `jira_base_url`, `jira_email`, `jira_api_token`): the credentials are tested, then stored like a normal add; the old file is never modified and its token is never displayed.
- **This environment → Tickets** opens a project picker (from `/rest/api/3/project/search`) and saves `tickets.source` + `tickets.projects` to `project.yaml`, keeping comments.

### Jira setup flow (guided)

1. Settings → Integrations → **Add Jira**: enter site (`acme.atlassian.net`) and email.
2. Grimoire opens `https://id.atlassian.com/manage-profile/security/api-tokens` in the browser. The user creates a token and pastes it into a masked input.
3. Grimoire calls `GET /rest/api/3/myself`. On success it writes the token to `secrets.yaml` and the reference to `integrations.yaml`.
4. On a later `401`, Grimoire marks the integration as failing and offers **Rotate token** (Atlassian tokens can expire).

A browser "Sign in with Atlassian" (OAuth via Atlassian's MCP server) is a possible later option ([Q-17](../open-questions.md)).

## Tracker port

```go
type TicketQuery struct { Projects []string; Extra string; Limit int }
type Tracker interface {
    Name() string
    Test(ctx context.Context) (account string, err error)
    ListAssigned(ctx context.Context, q TicketQuery) ([]ticket.Ticket, error)
    // projects: the environment's bound projects; GitHub uses them to resolve REPO-n keys.
    Get(ctx context.Context, key string, projects []string) (ticket.Ticket, error)
    Projects(ctx context.Context) ([]TrackerProject, error)
}
```
