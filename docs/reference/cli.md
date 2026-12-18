---
last_edited: 2026-08-29
---

# CLI reference

This page summarizes the command surface. Run `ntsk <command> --help` for the
current flag list in your installed binary.

`ntsk license` prints the attribution and MIT license.

## Global flags

| Flag | Meaning |
| --- | --- |
| `--workspace <path>` | Resolve project context from a specific workspace. |
| `--project <name>` | Select a project explicitly for project-scoped commands. |
| `--daemon <name>` | Target a named daemon catalog entry for this command. |
| `--as <actor>` | Override the actor for this command. |
| `--agent` | Emit concise agent-readable text. |
| `--json` | Emit machine-readable JSON. |
| `--format <mode>` | Select an output mode explicitly. General commands accept `human`, `json`, or `agent`; `quickstart` also accepts `contract`. |
| `--quiet` | Suppress non-essential output. |

`ntsk --version` prints the same build identity as the `version` command below
and honors `--json`/`--agent`. It is a root-level flag, so it is not accepted
on subcommands. There is no `-v` shorthand.

## Workspace initialization

```sh
ntsk init [--project <name>] [--with-agents] [--with-hooks] [--with-codex-hooks]
ntsk init [--replace | --reassign]
```

`ntsk init` writes the secret-free `.ntsk.toml` binding for the current
workspace. Pass `--project` to choose the project name explicitly instead of
deriving it from the git remote.

Pass `--with-agents` to add or refresh ntsk's marker-delimited guidance block
where coding agents look for workspace instructions. Existing real `AGENTS.md`
and `CLAUDE.md` files are both refreshed; if neither exists, ntsk creates
`AGENTS.md`. The block points coding agents at `ntsk quickstart`, the close
discipline, and the `work.*` attention conventions (see
[agent orchestration](../operations/agent-orchestration.md)); re-running the
command updates only ntsk's block and leaves other content untouched, so a
repo initialized before the `work.*` section shipped gains it on the next run.

When migrating from Beads, an existing `AGENTS.md` or real `CLAUDE.md` may still
carry a Beads integration block. ntsk leaves that file untouched and writes a
`<file>.ntsk-proposed` sidecar with the Beads block removed and ntsk guidance
added. Review the sidecar before replacing the original.

A symlinked `AGENTS.md` is refused before it is read; replace it with a regular
file before using `--with-agents`.

Pass `--with-hooks` to install the `work.attention` lifecycle hooks from the
[agent orchestration recipe](../operations/agent-orchestration.md#keep-attention-truthful-with-hooks)
into the workspace's Claude Code config. It additively installs two command-hook
entries in `.claude/settings.json`: `SessionStart` runs `ntsk attention-hook
start` for new, resumed, and cleared sessions (but not context compaction), and
`SessionEnd` runs `ntsk attention-hook end` only for terminal exits rather
than clear/resume transitions. Both use the
launcher-provided `NTSK_REF` and intentionally do nothing when it is absent.
Everything else in `settings.json` is preserved, re-running is a no-op, and a
symlinked `settings.json` or `.claude` directory is refused. Hook ownership and
config mutation use kit's shared agent-hook manager.

Pass `--with-codex-hooks` to install two additive `SessionStart` hooks in the
workspace's `.codex/hooks.json`. The contract hook injects the same canonical
briefing as `ntsk quickstart --format contract` on startup, resume, clear, and
context compaction. The
[attention harness](../operations/agent-orchestration.md#keep-attention-truthful-with-hooks)
runs `ntsk attention-hook start` on startup, resume, and clear, but not
compaction; it uses the launcher-provided `NTSK_REF` and does nothing when the
variable is absent. Codex has no stable session-end hook event yet, so pair the
attention hook with a launcher wrapper that runs `ntsk attention-hook end`
after Codex exits. Everything else in `hooks.json` is preserved, re-running is
a no-op, a symlinked `hooks.json` or `.codex` directory is refused, and a
pre-existing `[hooks]` table in `.codex/config.toml` produces a non-fatal
warning because Codex loads both files' hooks together.

## Agent contract output

```sh
ntsk quickstart --format contract
ntsk agent-instructions --format contract --workspace /path/to/workspace
ntsk quickstart --format contract --project example-project
```

The `contract` format prints ntsk's managed agent briefing without guidance-file
markers or terminal framing. It works outside an initialized workspace, does
not mutate workspace files, and comes from the same canonical text that
`ntsk init --with-agents` writes. `contract` is valid only for `quickstart` and
its `agent-instructions` alias; it conflicts with `--json` and `--agent` like
the other output modes.

## Model Context Protocol

```sh
ntsk [--workspace PATH | --project NAME] [--daemon NAME] [--as ACTOR] mcp serve
ntsk mcp serve --projects NAME[,NAME...]
ntsk mcp serve --all-projects [--enable-token-admin]
ntsk mcp serve --http HOST:PORT --http-token-env ENV_NAME
```

`ntsk mcp serve` starts Tasks' native MCP server over stdio by default.
`--http` selects Streamable HTTP instead; every HTTP listener requires an
inbound bearer from `--http-token-env`, and non-loopback binds also require
`--trust-private-network`. The server binds to the current workspace's project
by default. `--workspace` or `--project` selects one explicit project.
`--projects` fixes an allowlist of project names, pinned by immutable project
UID. `--all-projects` follows every project in the selected daemon catalog.
The startup scope and actor apply to every tool call. The initial catalog
contains 14 section loaders that progressively expose the detailed typed
tools. Optional `--storage-root` and repeatable `--storage-target
alias=path-or-DSN` enable the otherwise absent host-local JSONL tools. See the
[MCP reference](mcp.md) for transport configuration, the complete catalog,
scheduling formats, safety rules, and limits. Daemon-wide token tools are
absent unless `--enable-token-admin` is explicit.

## Issue lifecycle

Create:

```sh
ntsk create <title> \
  [--body TEXT | --body-file PATH | --body-stdin] \
  [--label LABEL] \
  [--owner NAME] \
  [--priority 0..4] \
  [--parent <ref>] \
  [--blocks <ref>] \
  [--blocked-by <ref>] \
  [--related <ref>] \
  [--meta key=value] \
  [--idempotency-key KEY] \
  [--force-new]
```

`--meta` binds string-valued metadata at creation and is repeatable.

List and inspect:

```sh
ntsk list [--status open|closed|all] [--limit N]
ntsk list [--label LABEL] [--no-label LABEL] [--owner NAME] [--unowned]
ntsk list [--meta key[=value]]
ntsk list --all [--status open|closed|all] [--limit N]
              [--priority N | --max-priority N]
              [--owner NAME | --unowned]
              [--label LABEL] [--no-label LABEL] [--meta key[=value]]
ntsk show <issue-ref> [--render]
ntsk search <query> [--limit N] [--include-deleted]
ntsk search <query> [--lexical | --hybrid | --semantic]
ntsk search <query> [--label LABEL] [--no-label LABEL]
```

`ntsk show --render` renders Markdown only in issue descriptions and comment
bodies. Headers, status, claims, labels, links, and metadata remain literal so
the surrounding issue record stays predictable. The built-in renderer is
Glamour. Set `NTSK_COLOR_MODE=light` or `NTSK_COLOR_MODE=dark` to give code
blocks a background suited to the terminal theme. In the default `auto` mode,
the one-shot CLI cannot safely determine background brightness, so it leaves
the code-block background unset instead of guessing. `NO_COLOR` still removes
rendered color through ntsk's normal output profile.

`--render` is incompatible with `--json` and `--agent`. Redirected output and
pipelines, including `ntsk show <issue-ref> --render | less -R`, intentionally
remain plain text. This version has no force-render option for non-terminal
output.

For `ntsk list`, `--meta` is repeatable. A bare key filters on presence,
while `key=value` filters on string equality. Multiple filters combine with
AND logic.

`ntsk list --all` applies the same filters across every non-archived project.
Its human and agent rows use qualified refs such as
`example-project#abc4`, and JSON rows include `project_name`. A scoped list
defaults to 200 rows; `list --all` defaults to no limit. Passing `--limit 0`
also means no limit. `--all` cannot be combined with `--project`.

Human `ntsk list` output groups fetched children beneath their fetched parents
with box-drawing connectors. When a parent is absent because it did not match
the filters, belongs to another project, or fell outside `--limit`, its child
stays visible as a top-level row. JSON and agent output remain flat in the
server's order.

By default `ntsk search` runs lexical (FTS) search. When the daemon has
[semantic search](../guide/semantic-search.md) configured, search
automatically fuses lexical and vector results. The mode flags are mutually
exclusive and force a strategy:

- `--lexical` — FTS only, exactly the default behavior on a daemon without
  embeddings.
- `--hybrid` — fuse the lexical and vector legs (reciprocal rank fusion).
- `--semantic` — vector (embedding) results only.

Search label matching is case-insensitive. Repeating `--label` requires every
named label; repeating `--no-label` excludes a result with any named label.
The filters apply before the lexical limit. Hybrid and semantic searches apply
the same rules while hydrating vector hits.

`--hybrid` and `--semantic` require `[search.embeddings]`; against a daemon
without it they return an error rather than silently falling back. If the
vector leg cannot run, or bounded label filtering exhausts its candidate
ceiling before filling the requested limit, only the default (auto) search
returns a labeled `degraded` response. An unavailable leg falls back to lexical
results; a bounded label search returns its reachable hybrid results. `--json`
and `--agent` output carry the effective `mode` and the degraded reason so the
downgrade is never silent. Explicit `--hybrid` and `--semantic` do not degrade:
they return an error (HTTP 503) when the vector leg cannot run or complete, just
as they return 400 when embeddings are not configured at all.

Before sending filters that an older daemon could silently ignore, the CLI
checks `api_schema_version`. Filtered search and filtered `ready --all` require
API 0.8.0 or newer; filtered `list --all` requires API 0.9.0 or newer. An older
daemon fails before the query with `daemon_api_too_old` and an upgrade message.
See [HTTP API compatibility](http-api.md#detecting-the-api-version).

Edit:

```sh
ntsk edit <issue-ref> \
  [--title TEXT] \
  [--body TEXT] \
  [--owner NAME] \
  [--priority 0..4 | --priority -] \
  [--parent <ref>] \
  [--blocks <ref>] \
  [--blocked-by <ref>] \
  [--related <ref>] \
  [--remove-parent <ref>] \
  [--remove-blocks <ref>] \
  [--remove-blocked-by <ref>] \
  [--remove-related <ref>] \
  [--comment TEXT]
```

Link flags (`--parent`, `--blocks`, `--blocked-by`, `--related`, and their
`--remove-*` counterparts) accept `short_id` (same project),
`project#short_id`, or a full ULID. Cross-project peers render as
`project#short_id` in `ntsk show` output and in `ntsk edit`'s one-line change
summary; same-project peers stay bare. `ntsk create`'s summary echoes link
refs as you supplied them (a ULID input echoes the ULID). Adds targeting
archived projects are rejected with a hint to unarchive the project first.
`--remove-*` flags work against archived or soft-deleted peers.

Move between projects:

```sh
ntsk move <issue-ref> <project> [--dry-run] [--comment TEXT]
```

`move` keeps the issue UID and history, then assigns the issue to the target
project. The target project is resolved the same way as `ntsk projects show`.
The issue's target `short_id` is assigned by the daemon during the move, so it
may differ from the source `short_id` if the target project already has a
collision. `--dry-run` is a client-side preview: it resolves the source issue
and target project without mutating anything.

Links survive a move — `parent`, `blocks`/`blocked-by`, and `related` edges
are never removed or rewritten. See the link-flag reference above for
cross-project ref syntax and rendering rules.

Comment:

```sh
ntsk comment <ref> [--body TEXT | --body-file PATH | --body-stdin]
ntsk comment edit <ref> <comment-uid> \
  [--body TEXT | --body-file PATH | --body-stdin]
```

`ntsk comment edit` replaces the current comment body while preserving the
comment UID, author, creation time, and thread position. Use it for
pre-federation content redaction; it does not rewrite historical events that
have already been shared.

Close:

```sh
ntsk close <ref> --done --message <text> \
  [--commit <sha>] \
  [--pr <url>] \
  [--test <command>] \
  [--reviewed <path>] \
  [--evidence <type:value>]
```

Evidence is validated against the close reason:

| Reason | Evidence rule |
| --- | --- |
| `done` | One or more of `commit`, `pr`, `test`, `reviewed-paths`, or `external` |
| `wontfix` | No evidence; any evidence item is rejected |
| `duplicate` | Exactly one `duplicate-of` item |
| `superseded` | Exactly one `superseded-by` item |
| `audit-no-change` | Exactly one `no-change-audit` item; `reviewed-paths` is optional |

Use `external:<account>` for completed work that has no repository artifact or
command to cite. The value is a non-empty, free-text account of where and how
the work was done, for example:

```sh
ntsk close <ref> --done \
  --message "Arranged the meeting by email and sent the calendar hold." \
  --evidence "external:email thread archived; calendar hold sent"
```

External evidence is an attributable account, not independently verified
proof. It remains visible as `external` in `ntsk audit closes` evidence types.

Other close reasons:

```sh
ntsk close <ref> --wontfix --message <rationale>
ntsk close <ref> --duplicate-of <ref> --message <pointer>
ntsk close <ref> --superseded-by <ref> --message <pointer>
ntsk close <ref> --audit-no-change \
  --message <scope-and-verification> \
  --evidence "no-change-audit:<rationale>" \
  --reviewed <path>
```

Reopen:

```sh
ntsk reopen <ref> [--comment TEXT]
```

Delete, restore, and purge:

```sh
ntsk delete <ref> --force --confirm "DELETE <qualified-id>"
ntsk restore <ref>
ntsk purge <ref> --force --confirm "PURGE <qualified-id>"
```

`delete` is reversible with `restore`; `purge` is irreversible. The
confirmation string is the issue's qualified short ID, for example
`DELETE ntsk#abc4`. Agents must not run `delete` or `purge` unless the user
explicitly asks for that exact operation and ref.

## Labels, ownership, and claiming

```sh
ntsk label add <ref> <label> [--comment TEXT]
ntsk label rm <ref> <label> [--comment TEXT]
ntsk labels

ntsk assign <ref> <owner> [--comment TEXT]
ntsk unassign <ref> [--comment TEXT]
ntsk claim <ref> [--force] [--comment TEXT]
```

`ntsk claim` atomically sets ownership to the current actor and fails if the
issue is already owned by someone else unless `--force` is used.

## Issue metadata

```sh
ntsk schedule <ref> <date-or-time|-> [--if-match <rev>]
ntsk deadline <ref> <date-or-time|-> [--if-match <rev>]
ntsk meta set <ref> <key> <value> [--json-value] [--if-match <rev>]
ntsk meta unset <ref> <key> [--if-match <rev>]
ntsk meta get <ref> [key]
```

`ntsk meta set` stores the value as a JSON string by default; `--json-value`
treats the value as raw JSON. For optimistic concurrency, pass `--if-match
<rev>` (accepts `7` or `rev-7`) to fail with HTTP 412 on conflict; `unset`
takes the same guard. `ntsk meta unset` clears a key (null merge-patch). `ntsk meta get` prints the whole
metadata object or one key, and honors the global `--json` and `--agent`
flags.

`ntsk schedule` sets the reserved `scheduled_on` value, and `ntsk deadline`
sets `deadline_on`. Pass `-` to either command to clear its value. A date or
time can use `YYYY-MM-DD`, local `YYYY-MM-DDTHH:MM[:SS]`, or an RFC 3339 UTC
instant that ends in `Z`. A local value uses the issue timezone, then the daemon
timezone, then UTC. Numeric offsets are not accepted. `--if-match` has the same
revision behavior as the metadata commands.

Use `scheduled_on` to keep an issue out of `ready` and `next` until a date or
time. Use `someday=true` to park it with no date. A deadline value is only a
deadline; it does not park the issue:

```sh
ntsk schedule abc4 2026-09-01T09:30
ntsk schedule abc4 -
ntsk deadline abc4 2026-09-01T17:00
ntsk deadline abc4 -
ntsk meta set abc4 someday true --json-value
ntsk meta unset abc4 someday
```

See the [metadata conventions](metadata.md) for all reserved and standard keys.

## Coordination and wait

```sh
ntsk wait <ref> [<ref>...] [--until closed|attention|needs-human|stuck] \
  [--timeout <dur>] [--any|--all] [--poll-interval <dur>]
```

`ntsk wait` is a read-only blocking wait. It defaults to `--until closed` and
`--all` (waiting for every ref). In attention modes, a closed issue also
completes the wait. A timeout exits with a dedicated nonzero code and covers the
whole command, including project/ref resolution and polling.

Both duration flags require an explicit unit using Go duration syntax, such as
`30s`, `5m`, or `1h30m`. A bare number is ambiguous and rejected; the error
suggests the equivalent seconds-qualified spelling.

## Ready work

```sh
ntsk ready [--limit N] [--unowned] [--owner NAME]
ntsk ready [--label LABEL] [--no-label LABEL]
ntsk ready --all
ntsk next [--unowned] [--owner NAME]
ntsk next [--label LABEL] [--no-label LABEL]
ntsk next [--all] [--full]
```

`ready` returns open issues that do not have an open blocking predecessor. It
also excludes parked issues: `someday=true` and a future `scheduled_on` value
are not actionable. A date or local date-time uses the issue `timezone`, then
the daemon's configured `timezone`, then UTC. An RFC 3339 timestamp ending in
`Z` becomes ready at that exact instant. Numeric offsets are not accepted. Past
and unset values remain eligible. The browser ready collection follows the
same rule.

Filters combine with AND logic. `--all` lists ready issues across every
non-archived project; the scoped filters (`--unowned`, `--owner`, `--label`,
`--no-label`) compose with it, so a cross-project queue view such as "every
unowned ready issue labeled `handoff-to:example-host`" is a single query.
`--all` cannot be combined with `--project`.

`next` selects one issue from the same ready candidates. Selection is
deterministic: any explicitly prioritized candidate beats every unprioritized
candidate, and the lowest numeric priority wins (P0 before P1). Equal
priorities retain the ready API's order. If no candidate has a priority,
`next` returns the first row in that order. This selection does not reorder
`ntsk ready`.

The scoped `--unowned`, `--owner`, `--label`, and `--no-label` filters have the
same meaning for `next` as for `ready`; `--unowned` and `--owner` are mutually
exclusive. `next --all` searches all non-archived projects; like `ready --all`
it composes with the scoped filters but cannot be combined with `--project`.
`next` has no `--limit` flag because its result cardinality is always zero or
one. Because there is no summary or footer to suppress, `--quiet` does not
change either the selected record or the empty result.

Compact output contains exactly one selected issue or a successful empty
result. Human mode prints one ready-style row or `No ready issues.`; agent mode
prints one `OK next ...` record or `OK next found=false`; JSON returns
`{"kata_api_version":1,"issue":<selected-issue>}` or
`{"kata_api_version":1,"issue":null}`. Global compact results use a qualified
`example-project#abc4` reference. Pass `--full` to render the selected issue
with the same detail and sections as `ntsk show`. An empty `next --full` result
uses the same successful empty output as compact mode.

## External sync

```sh
ntsk sync github enable [--repo example-org/example-repo] [--host github.com] [--interval 5m] [--title-prefix=false]
ntsk sync github disable
ntsk sync github status
ntsk sync github once
```

`ntsk sync github enable` configures one-way GitHub issue sync for the current
project. When `--repo` is omitted, ntsk tries to infer the GitHub repository
from the project's git aliases; pass `--repo owner/repo` when inference is
missing or ambiguous. v1 accepts `github.com` and exact GitHub Enterprise
hostnames listed in `NTSK_GITHUB_SYNC_ALLOWED_HOSTS`; `--host` selects one of
those hosts, and `--interval` sets the daemon polling interval. Imported issue
titles are prefixed as `[GitHub #123] Original title` by default; pass
`--title-prefix=false` to preserve GitHub titles without the prefix.

GitHub sync is daemon-side. The daemon resolves credentials from a matching
`[[github_sync.app]]` entry, then `[github_sync].token_env` (default
`NTSK_GITHUB_TOKEN`) only when `[github_sync].token_host` matches the binding
host, then `gh auth token --hostname <host>` as a local fallback. The `gh`
fallback is only an auth source; repository, issue, comment, and parent data
are fetched by ntsk's HTTP client. In remote-client mode, the remote daemon's
credential configuration is the one that matters, not the client workstation's.
JSONL restore imports issue sync bindings as disabled until they are
re-enabled locally.

Synced issues are GitHub-owned for title, body, state, labels, owner, imported
GitHub comments, and GitHub-sourced parent links. Treat those fields as
read-mostly in ntsk: local issue or comment edits are not written back to GitHub
and can be overwritten by newer GitHub state. Only the first GitHub assignee
maps to the ntsk owner.

`disable` stops polling but preserves the binding and import mappings.
`status` reports the current binding and last sync outcome. `once` runs an
immediate sync through the daemon and requires an enabled binding.

V1 does not write back to GitHub, import timeline events, import pull requests,
propagate deleted or transferred issues, or propagate edited or deleted GitHub
comments.

## External root bridges

Bridges bind one ntsk issue to one root object in an external system through a
configured connector process. The daemon reads connector instances from
`[[connector]]` tables in `<NTSK_HOME>/config.toml` (see the
[configuration reference](configuration.md)); connector authors implement the
[connector protocol](connector-protocol.md).

```sh
ntsk connector list
ntsk connector status <instance>
ntsk connector field list <instance>
ntsk connector field map <instance> <ntsk-field> --external <selector>
ntsk connector field unmap <instance> <ntsk-field>
```

`ntsk connector list` reports the configured instances, `status` shows one
instance's safe status without credentials, and the `field` subcommands
inspect and manage bidirectional field mappings. Tasks planning-field mappings
are limited to `scheduled_on` and `deadline_on`.

```sh
ntsk bridge bind <issue> --connector <instance> --external <locator> [--publish-comments]
ntsk bridge show <issue>
ntsk bridge reconcile <issue>
ntsk bridge pause <issue> [--reason <text>]
ntsk bridge resume <issue>
ntsk bridge resolve-field <issue> <kata-field> --use kata|external
ntsk bridge resolve-comment <issue> --adopt <external-comment-id> | --retry | --skip
ntsk bridge unbind <issue>
```

Every command in this section requires daemon-wide connector administration.
In token identity mode, DB-backed tokens have this authority only when
`allow_identity_connector_administration` is enabled; see the
[configuration reference](configuration.md#token-identity-mode).

`bind` attaches an issue to an existing external root that the connector
resolves from `--external`. While a binding is active, the external root owns
the bound title and body. Inbound comments and lifecycle sync are enabled by
default; outbound comments require `--publish-comments` at bind time. `show`
reports the binding's policy and reconciliation status, and `reconcile` runs a
reconciliation pass now instead of waiting for the daemon's workers.

`pause` stops reconciliation with an optional operator-visible reason and
`resume` validates the binding before reconciliation restarts. When a mapped
field changed on both sides, `resolve-field` picks the winning side explicitly.
When outbound comment delivery is uncertain, `resolve-comment` either adopts
the exact external comment ID that was published, retries publication, or
skips the pending comment. `unbind` stops reconciliation permanently while
preserving the binding's history.

## Events and audit

```sh
ntsk events [--after N] [--limit N]
ntsk events --tail [--last-event-id N]
ntsk digest --since 24h [--until ...] [--project-id N | --all-projects] [--actor NAME ...]
ntsk audit closes [--actor NAME] [--reason done|wontfix|duplicate|superseded|audit-no-change]
```

`ntsk digest` groups recent activity by actor. `ntsk audit closes` is for
reviewing close discipline and finding lazy or duplicate closes.

## Projects

```sh
ntsk projects list
ntsk projects create <name>
ntsk projects show <project>
ntsk projects rename <project> <name>
ntsk projects merge <source> <target> [--rename-target NAME]
ntsk projects remove <project> [--force]
ntsk projects restore <project>
ntsk projects purge <project> --force --confirm "PURGE <project>" [--reason TEXT] [--json]
ntsk projects detach <alias-identity>
ntsk projects rewrite-author [<project>] --from <old-author> --to <new-author>
```

`projects create` creates or returns an active daemon project by name without
writing workspace files, attaching aliases, or changing `.ntsk.toml`. Use it
for projects that are not tied one-to-one with a repository workspace. If the
same name belongs to an archived project, restore it first or choose a
different name.

`projects remove` archives a project (reversible with `restore`). The name
stays reserved while archived.

`projects purge` permanently deletes an archived project and frees its name.
The project must be archived first; purging an active project fails with
`project_not_archived`. Both `--force` and an exact `--confirm "PURGE
<project>"` string are required. Pass `--reason` to record a note in the audit
tombstone. Pass `--json` to receive the tombstone with row counts.

A project that has a federation binding cannot be purged. Spokes must run
`ntsk federation leave <project>` first. Hub purge is not currently supported.

`projects rewrite-author` rewrites exact matches in the current issue author,
issue owner, comment author, and link author fields. It is project-scoped,
idempotent, and intended for current-state identity hygiene before exporting,
sharing, or enrolling a project in federation; it is not a historical event
redaction tool. If `<project>` is omitted, ntsk resolves the project from
`--project` or the current workspace.

## Metaprojects

Metaprojects group tasks across existing projects without moving or copying
them. They are optional, and a task can belong to several groups. The commands
work without a workspace binding; use qualified task refs or full UIDs when
adding tasks from other projects.

```sh
ntsk metaprojects create release-preparation --body 'Coordinate related work'
ntsk metaprojects add release-preparation first-project#abc4 second-project#def5
ntsk metaprojects list
ntsk metaprojects show release-preparation --status all
ntsk metaprojects edit release-preparation --body-file purpose.md
ntsk metaprojects rm release-preparation first-project#abc4
ntsk metaprojects remove release-preparation
```

`create` and `edit` accept `--body`, `--body-file` or `--body-stdin` and the
existing repeatable `--meta key=value` convention. Values are strings by
default; add `--json-value` to store arrays or objects, for example
`--meta 'work.documents=["example-project/brief"]' --json-value`.
`edit --unset-meta key` removes a metadata key. `show` accepts
`--status open|closed|all` and `--limit`; the default status is open.
All commands support the usual JSON and agent output modes. Group refs may
be names or stable group UIDs. Edit and remove fetch the group's current
revision and send its optimistic concurrency guard; a concurrent edit is
reported instead of overwritten.

`add` and `rm` apply the complete supplied set atomically and are idempotent.
For a temporarily unavailable task, `rm` accepts its full UID without needing
a current task projection. Removing a group preserves tasks, history, claims,
dependencies and evidence. Grouping never starts execution or prepares files.

```sh
ntsk list --all --metaproject release-preparation --metaproject documentation
```

Repeated `--metaproject` selects the **union (OR)** and returns each task once;
repeated `--label` still selects the intersection (AND). Existing project
scoping remains unchanged: include `--all` to search across projects. The CLI
requires API schema 0.15.0 for grouping, so an older daemon cannot silently
ignore a membership filter.

## Web UI

```sh
ntsk ui
ntsk ui <issue-ref>
```

`ntsk ui` opens the Inbox in the daemon-served browser application. With an
issue ref, it accepts the same bare short ID, project-qualified short ID, and
full ULID forms as `ntsk show`:

```sh
ntsk ui abc4
ntsk ui example-project#abc4
ntsk ui 01HZNQ7VFPK1XGD8R5MABCD4EX
```

Tasks resolves the ref before launching and opens the stable
`/kata?scope=<project-uid>&issue=<issue-uid>` route. A default loopback daemon
opens directly; the browser transparently creates its local-web session on that
origin, including when the daemon also has a static API token.

The remaining browser-session authority is split between an HttpOnly cookie
and same-tab session storage. Reloading that tab preserves the session. A fresh
tab on the default loopback UI transparently creates its own local-web
session, so the URL reported by `ntsk daemon status` can be opened directly.
Identity-authenticated, proxied, and non-loopback origins require login.
Daemon restart invalidates the process-scoped session. Presentation
preferences survive only when the browser origin remains the same.

The canonical browser route is `/kata`. Its independent query state uses
`view=<name>`, `scope=<project-uid>`, `issue=<issue-uid>`, and `graph=1`, so an
issue selection preserves the active collection and project context. `/`
redirects visibly to `/kata`. Collection filters also stay in the query string.
Project and issue references use their full 26-character UIDs so renames,
moves, and status changes do not break bookmarks.

Local Unix-socket daemons bind an available loopback browser port by default.
An explicit `[web].listen` wins; port `0` also asks the operating system to
assign an available port, while a nonzero port keeps the browser origin fixed.
`ntsk daemon status` reports the resolved web UI URL. With an assigned port,
bookmarks and origin-local preferences belong to that origin for the current
daemon run.

Without `--daemon`, `ntsk ui` opens the local browser gateway. The daemon
selector lists the named targets from `<NTSK_HOME>/config.toml`, initially
selects `active_daemon`, and switches targets without leaving the local browser
origin. Configured credentials remain in the daemon and are never sent to the
browser. The application remembers the active route separately for each
daemon.

`ntsk ui --daemon <name>` opens that target directly. Authenticated remote
targets use their canonical login origin and return to the requested path
after login. Tasks never puts a remote token or another credential in the URL.

## Daemon and diagnostics

```sh
ntsk daemon start [--foreground] [--listen <host:port>] [--insecure-readonly]
ntsk daemon status
ntsk daemon locate [--json | --agent]
ntsk daemon stop
ntsk daemon restart [--listen <host:port>] [--insecure-readonly]
ntsk daemon reload
ntsk daemon logs --hooks [--tail]
ntsk health
ntsk whoami
ntsk quickstart
ntsk version [--json]
ntsk --version
ntsk update [--check] [--force] [--yes]
ntsk tui [issue-ref]
```

`ntsk version --json` is a local-only machine-readable version check. It does
not require a workspace or a running daemon. The output is a single JSON object:

```json
{
  "kata_api_version": 1,
  "name": "ntsk",
  "version": "v0.6.0",
  "commit": "abcdef0",
  "built": "2026-07-12T12:00:00Z",
  "distribution": "homebrew",
  "go": "go1.27.0",
  "os": "linux",
  "arch": "amd64",
  "agent_format": 1
}
```

`name` is the canonical tool name. `version` is the semantic version for a
release build; development builds may report a development identifier.
`commit` and `built` identify the source revision and build time.
`distribution` identifies the package manager that owns the binary and is an
empty string for ordinary archives and source builds. `go`, `os`, and `arch`
describe the build runtime and target. `agent_format` is the version of the
agent-readable text contract. Consumers should use
`kata_api_version` to select the JSON schema and ignore additional fields they
do not recognize. Plain `ntsk version` retains its human-readable output.
`ntsk --version` is an equivalent spelling of the same command and accepts the
same output-mode flags.

`ntsk update --check` checks Tasks' GitHub release feed without installing.
Its JSON result includes `distribution` and `package_release_may_lag`, plus an
`upgrade_hint` when a package manager owns the binary. The package release may
trail a new GitHub tag, so the hint is guidance rather than a promise that the
new version is already packaged. On package-managed builds, plain `ntsk update`
and install-capable flag combinations fail with exit code 2 before constructing
the update client; upgrade through Homebrew or the owning system package
manager instead. Ordinary archives retain the self-installing update behavior.

Local commands auto-start the daemon when appropriate. `daemon start` starts a
background daemon and returns after startup is confirmed. If the running local
daemon was auto-started with `autostart_idle_timeout` in effect, `daemon start`
stops it and starts an explicit daemon in its place, reporting the replaced
PID; a resident daemon is reported as already running. Use
`daemon start --foreground` for service managers, hosted deployments, and any
setup where the daemon process should stay attached to the terminal. `daemon
restart` gracefully stops any running local daemon, waits for it to exit, and
starts a replacement using the configured listener. It validates replacement
settings before stopping the current daemon; use the restart flags to repeat
transient startup overrides. Background start and restart output reports the
resolved web UI URL on its own line after the daemon transport address.
`daemon status` reports the running daemon's address, web UI URL, PID, version,
and uptime.
`daemon locate` selects the same endpoint as ordinary CLI commands, starts a
stopped local selection, and prints connection metadata without exposing
credentials. Its JSON form is the supported discovery interface for external
clients; see [Daemon discovery](daemon-discovery.md) for precedence, address
forms, and the output schema.
When a live local daemon record exists but its endpoint cannot be reached,
client commands report the PID, endpoint, and underlying connection error
instead of treating the daemon as stopped or attempting to start another one.
`ntsk agent-instructions` is an alias for `ntsk quickstart`.
For TCP listener auth modes, including trusted private-network bearer auth,
read-only experiments, and explicit tokenless private-network writes, see
[Remote daemon](../operations/remote-daemon.md).

`ntsk tui` opens the interactive issue browser. Pass an optional issue ref,
such as `ntsk tui abc4`, to open that issue's detail view directly. The ref
accepts the same bare short ID, qualified short ID, and full UID forms as
`ntsk show`.

In the issue list, `v` toggles between nested and flat views: nested groups
children under parents, while flat shows matching issues as peers in list
order. Returning from flat to nested starts with parents collapsed. In nested
view, `space` or right arrow expands the selected parent, left arrow collapses
it, and `E` toggles every parent in the current list. `E` expands all when any
parent is collapsed, then collapses all when every parent is already expanded.

`PgUp` and `PgDn` page by the visible issue-list window. When a page lands on
the first or final page, the cursor keeps its screen row; pressing the same page
key again at that boundary jumps to the first or last issue.

The TUI appends local daemon transport diagnostics to
`<NTSK_HOME>/runtime/<dbhash>/tui.log`, including retried stale-socket failures
and request paths. Use that file when an interactive fetch reports a local
daemon connection error.

### PostgreSQL schema operations

```sh
ntsk storage postgres migrate [--dsn POSTGRES_DSN] [--schema NAME]
ntsk storage postgres status [--dsn POSTGRES_DSN] [--schema NAME]
```

`migrate` installs or advances the dedicated schema with a privileged
credential. `status` performs a read-only exact-version readiness check and is
safe for the restricted runtime credential. Both commands honor `NTSK_DSN`,
`NTSK_POSTGRES_SCHEMA`, and `[storage.postgres]`; neither prints the DSN. Prefer
environment or PostgreSQL password-file credentials over `--dsn` so secrets do
not appear in process listings. See [PostgreSQL
operations](../operations/postgres.md).

## Backup and import

```sh
ntsk export [--project NAME] [--project-id N] [--output PATH]
ntsk export --allow-running-daemon --output PATH

ntsk import --input PATH --target PATH_OR_POSTGRES_DSN [--force]
ntsk import --merge --input PATH --target PATH_OR_POSTGRES_DSN
ntsk import --source-format beads
```

Export reads host-local storage directly. It refuses `--daemon` and configured
remote server targets rather than silently exporting an unrelated local
database; run it on the daemon host with the intended storage configuration.

Without `--merge`, the ntsk-format `import` creates a fresh SQLite database at a
target path or a fresh Postgres `kata` schema at a Postgres DSN. An initialized
target requires `--force`, which atomically replaces ntsk-owned state.

`--merge` instead adds exactly one non-system project snapshot to an existing
SQLite or Postgres target. It remaps numeric database IDs while preserving
portable identities and leaves unrelated projects unchanged. A multi-project
snapshot or any imported UID that already exists in the target causes the
transaction to be refused. Stop every daemon using the target first. See
[Backup and restore](../operations/backup-restore.md) for name collisions,
cross-project links, and credential-state handling.

The `--source-format beads` form is different: it drives the `bd` CLI and
merges into the current project. See [Migrating from
Beads](../guide/migrating-from-beads.md).

## Remote and identity tokens

```sh
ntsk tokens create --actor <actor> [--name <name>]
ntsk tokens list
ntsk tokens revoke <id>
```

Identity tokens are used when a remote/shared daemon has
`require_token_identity = true`.

## Federation

```sh
ntsk federation identity
ntsk federation enable --project <project>
ntsk federation enroll --project <project> --spoke-instance <uid> --hub-url <url> \
  --actor <actor> [--allow-insecure]
ntsk federation join --project <project> --hub-url <url> --hub-project-id <id> \
  --token <token> --actor <actor> [--push]
ntsk federation join --project <existing-project> --hub-url <url> \
  --hub-project-id <id> --token <token> --actor <actor> --push --adopt-existing
ntsk federation rebind <spoke-project> --hub <catalog-name>
ntsk federation rebind --all --hub <catalog-name>
ntsk federation status
ntsk federation enrollments list
ntsk federation revoke <enrollment-id>
ntsk federation lease acquire <issue-ref> [--ttl 30m]
ntsk federation lease release <issue-ref>
ntsk federation quarantine list
ntsk federation quarantine show <id>
ntsk federation quarantine retry <id> --confirm "RETRY FEDERATION BATCH <id>" --reason <text>
ntsk federation quarantine skip <id> --confirm "SKIP FEDERATION BATCH <id>" --reason <text>
```

`ntsk federation enroll --project <project> --hub-url <url>` sends the
enrollment API call to `<url>` using normal daemon API auth
(`NTSK_AUTH_TOKEN` or `[auth].token`). It creates `<project>` on that hub if it
does not already exist, then enables federation and creates the enrollment. The
CLI should otherwise remain pointed at the spoke daemon so the printed join
command can include `--adopt-existing` when the spoke project already exists.
Use `ntsk federation enroll --adopt-existing` when adopting a differently named
spoke project, then edit the printed join command's `--project` value.

`--adopt-existing` is a current-state cutover. It removes the spoke project's
pre-adoption event history from the live event stream and queues fresh snapshots
for federation. Run `ntsk --project <project> export --output <path>.jsonl`
first if you need to retain that local event timeline.

Before enrolling a project, `ntsk projects rewrite-author <project>
--from <old-author> --to <new-author>` rewrites exact matches in the current
issue author, issue owner, comment author, and link author fields. It is
project-scoped, idempotent, and intended for current-state identity hygiene
before federation snapshots are emitted; it is not a historical event redaction
tool.

After changing a hub's named `[[daemon]]` entry to a new HTTPS address, use
`ntsk federation rebind` to move an existing spoke without reenrollment or
cursor reset. `--daemon` continues to select the spoke daemon receiving the
mutation; `--hub` names the replacement hub catalog entry owned by that spoke
daemon. `--all` processes every local spoke in project-ID order, reports every
result, and returns nonzero if any spoke failed. Plaintext replacement targets
are rejected.

Federation is an operator workflow. Most users never need these commands.
Issue edits on push-enabled federated spokes remain local-first; use
`ntsk federation lease acquire` only when you want exclusive coordination on an
issue. A live lease held by another actor blocks non-comment mutations until it
is released or expires.

`ntsk federation quarantine list` reports every active quarantine with its
project, direction, event range, creation time, and retained error. Use
`ntsk federation quarantine show <id>` for the complete event UID list before
retrying or skipping. Retry preserves the push cursor and resends the same
events; skip advances past the range and means those events will not reach the
hub. Do not repair quarantine state by editing SQLite directly.

## Ref forms

Issue refs accept a bare short ID, a qualified short ID, or a full ULID:

```text
abc4
ntsk#abc4
01HZNQ7VFPK1XGD8R5MABCD4EX
```

Legacy numeric refs no longer resolve.
