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

GraphQL API (`https://api.linear.app/graphql`) with a personal API key from `secrets.yaml`. Query: `viewer.assignedIssues` filtered by team keys from `project.yaml`. The description is already Markdown.

## GitHub (M6)

Use the `gh` CLI when it's available and authenticated (`gh auth status`). Otherwise fall back to the REST API with a token from `secrets.yaml`. MVP uses:

- PR for the task branch: exists? link, status, checks
- Review comments → `feedback.md` input for `/grimoire:address-feedback`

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
type TicketQuery struct { Projects []string; Extra string; Text string; Limit int }
type Tracker interface {
    Name() string
    Test(ctx context.Context) error
    ListAssigned(ctx context.Context, q TicketQuery) ([]ticket.Ticket, error)
    Get(ctx context.Context, key string) (ticket.Ticket, error)
}
```
