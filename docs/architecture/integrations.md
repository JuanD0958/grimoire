# Integrations

Grimoire integrations are **native** connectors that Grimoire itself uses. They are separate from Claude Code plugins: Claude may also have a Jira plugin, but listing tickets never depends on it.

## Jira (first, M3)

- **Target:** Jira Cloud REST API v3. Jira Server/Data Center is out of scope for the MVP ([Q-11](../open-questions.md)).
- **Auth:** email + API token, sent as Basic auth. The token is stored in the Keychain under `grimoire/jira/<integration-id>`.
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

GraphQL API (`https://api.linear.app/graphql`) with a personal API key from the Keychain. Query: `viewer.assignedIssues` filtered by team keys from `project.yaml`. The description is already Markdown.

## GitHub (M6)

Use the `gh` CLI when it's available and authenticated (`gh auth status`). Otherwise fall back to the REST API with a token from the Keychain. MVP uses:

- PR for the task branch: exists? link, status, checks
- Review comments → `feedback.md` input for `/grimoire:address-feedback`

## Manual tasks

Users can also create a task without a tracker (key format `LOCAL-<n>`, with a title and Markdown description). This is cheap to build and useful for testing and offline work. It ships in M3 next to Jira.

## Credentials

- `integrations.yaml` stores only `token_ref: keychain:<service>/<account>`.
- Access goes through `ports.Secrets` (`zalando/go-keyring`), so other OSes can be supported later.
- Secrets are never logged. The HTTP client's debug logging redacts `Authorization`.
- Settings → Integrations offers: add, test, rotate token, remove (which deletes the Keychain item after confirmation).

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
