---
last_edited: 2026-08-27
---

# Model Context Protocol server

Nostreka Tasks identifies its MCP server as `tasks`. Tool names use the `tasks.` prefix.

Tasks includes a native Model Context Protocol (MCP) server for coding agents
and other MCP clients. It supports stdio and Streamable HTTP transport and
gives typed access to Tasks issue data, administration, automation, and event
workflows.

```sh
# The current workspace's project (default)
ntsk mcp serve

# One explicit project
ntsk --workspace /path/to/repository mcp serve
ntsk --project example-project mcp serve

# A fixed project allowlist
ntsk mcp serve --projects example-project,shared-project

# Every project visible to the selected daemon
ntsk mcp serve --all-projects

# Add explicit daemon credential administration
ntsk mcp serve --all-projects --enable-token-admin
```

With the default stdio transport, JSON-RPC uses stdin and stdout. Tasks writes
no status text or logs to stdout. The actor is fixed when the process starts
and uses the normal precedence: `--as`, `NTSK_AUTHOR`, `USER`, Git `user.name`,
then `anonymous`.

## Transport

The default transport is stdio. Use `--http` to run a Streamable HTTP listener
instead:

```sh
export NTSK_MCP_HTTP_TOKEN='<random bearer token>'
ntsk mcp serve --all-projects \
  --http 127.0.0.1:8080 \
  --http-token-env NTSK_MCP_HTTP_TOKEN
```

Configure the MCP client with `http://127.0.0.1:8080/mcp` and the same bearer
token. `--http-token-env` names the environment variable that the Tasks process
reads; the token value does not appear in the process arguments. Every HTTP
listener requires this inbound bearer, including a loopback listener. This
credential protects the MCP listener and is separate from the daemon
credential that the Tasks process uses for its own API calls.

Loopback listeners require the exact configured Host and reject cross-origin
requests. A non-loopback listener additionally requires
`--trust-private-network` and a literal non-public IP or wildcard bind:

```sh
ntsk mcp serve --all-projects \
  --http 0.0.0.0:8080 \
  --http-token-env NTSK_MCP_HTTP_TOKEN \
  --trust-private-network
```

Use that plaintext mode only on an operator-trusted private network or behind
an HTTPS reverse proxy. Public IPs and DNS hostnames are rejected. The
listener also serves unauthenticated `GET` and `HEAD` requests at `/healthz`;
the probe returns only readiness text and disables caching.

## Client configuration

A typical stdio client command has this shape:

```json
{
  "command": "ntsk",
  "args": ["mcp", "serve"]
}
```

Use `--daemon <name>` to select a configured daemon. The normal client
settings also apply, including `NTSK_SERVER`, bearer authentication,
private-network checks, and Unix socket discovery. The server checks the
daemon's `api_schema_version` once at startup and refuses to serve a daemon
older than API `0.11.0` (see the [HTTP API version history](http-api.md));
upgrade the daemon rather than the MCP client in that case.

When the selected daemon advertises effective auto-start idle shutdown in its
health response, the MCP server sends a marked liveness ping immediately and
then waits half of the advertised timeout after each completed attempt. The
marked keepalive uses `GET /api/v1/ping` and runs for the lifetime of the
`ntsk mcp serve` process in both stdio and `--http` modes. This keeps a quiet
stdio session usable and keeps a
streamable-HTTP bridge ready for future clients without relying on the MCP
process's local Tasks configuration.
Stop the MCP server process when that bridge should no longer keep the selected
daemon resident.

## Project scope

The server binds the current workspace's project by default, so a bare
`ntsk mcp serve` never grants an MCP peer more authority than the repository
it was launched for. Broader boundaries are explicit startup choices:

- `--workspace` or `--project` serves one explicit project. Bare issue
  references remain valid in one-project mode.
- `--projects` resolves the supplied names once and keeps their immutable
  project UIDs. A later rename does not change the boundary, and a member
  that is later archived or merged away drops out without disabling the
  remaining allowlist.
- `--all-projects` follows the selected daemon's active project catalog for
  long-lived clients that need every project the daemon can access.

Multi-project issue reads and writes use `project#ref`. Project-list tools can
read all projects in scope. Multi-project results carry a `projects` list and
omit the singular `project` field; multi-project search interleaves each
project's own ranking (per-project scores are not comparable) and reports
`mode: "mixed"` when projects resolve different effective search modes. Issue creation and other project-selected writes
require an explicit `project` in multi-project mode. Project administration —
create, rename, metadata, merge, archive, restore, and purge — requires the
`--all-projects` daemon-wide scope; a scoped server can read its projects but
cannot alter or destroy the catalog it was bound to.

Tool calls cannot change the startup actor or expand the startup scope. The
daemon remains authoritative for authentication, attribution, revision
checks, federation trust, claims, and mutation policy. Scoped servers replace
close-guard refusal messages (`parent_has_open_children`,
`sibling_throttle`, `duplicate_message`) with scope-safe guidance because
the daemon prose can name children, siblings, and prior closes in other
projects.

## Progressive tool catalog

The initial catalog contains 14 read-only section loaders. Call the applicable
loader, then refresh the tool list when the server sends the standard
`notifications/tools/list_changed` notification. This exposes only the detailed
typed tools needed for the current task instead of placing all 67 tools in the
model context at startup.

| Loader | Detailed tools |
| --- | --- |
| `tasks.load_issue_discovery` | `tasks.search`, `tasks.list`, `tasks.show`, `tasks.ready`, `tasks.next`, `tasks.labels`, `tasks.graph` |
| `tasks.load_issue_mutation` | `tasks.create`, `tasks.edit`, `tasks.comment`, `tasks.edit_comment`, `tasks.claim`, `tasks.set_label`, `tasks.set_metadata`, `tasks.set_schedule`, `tasks.set_deadline`, `tasks.move` |
| `tasks.load_issue_lifecycle` | `tasks.close`, `tasks.reopen`, `tasks.delete`, `tasks.restore`, `tasks.purge`, `tasks.wait`, `tasks.audit_closes` |
| `tasks.load_leases` | `tasks.lease_status`, `tasks.lease`, `tasks.lease_force_release`, `tasks.lease_steal` |
| `tasks.load_projects` | `tasks.projects`, `tasks.project_create`, `tasks.project_update`, `tasks.project_merge`, `tasks.project_remove`, `tasks.project_restore`, `tasks.project_purge` |
| `tasks.load_tokens` | `tasks.tokens`, `tasks.token_create`, `tasks.token_revoke` when `--enable-token-admin` is set in daemon-wide mode |
| `tasks.load_system` | `tasks.system` |
| `tasks.load_federation` | `tasks.federation_status`, `tasks.federation_enrollment_revoke`, `tasks.federation_rebind`, `tasks.federation_leave`, `tasks.federation_quarantine` |
| `tasks.load_sync` | `tasks.sync_status`, `tasks.sync_update`, `tasks.sync_once` |
| `tasks.load_recurrence` | `tasks.recurrences`, `tasks.recurrence_update`, `tasks.recurrence_delete` |
| `tasks.load_activity` | `tasks.digest`, `tasks.events` |
| `tasks.load_import` | `tasks.import_issues` |
| `tasks.load_external_roots` | `tasks.connectors`, `tasks.connector_fields`, `tasks.connector_field_map`, `tasks.connector_field_unmap`, `tasks.bridge_bind`, `tasks.bridge_show`, `tasks.bridge_reconcile`, `tasks.bridge_pause`, `tasks.bridge_resume`, `tasks.bridge_resolve_field`, `tasks.bridge_resolve_comment`, `tasks.bridge_unbind` |
| `tasks.load_storage` | `tasks.storage_export`, `tasks.storage_import` when host storage is enabled |

`tasks.connectors`, `tasks.connector_fields`, `tasks.connector_field_map`,
`tasks.connector_field_unmap`, and `tasks.bridge_bind` require the
`--all-projects` daemon-wide scope. The remaining bridge tools operate on
already-bound issues inside the startup project scope.

Loaders are idempotent. A loader reports `available=false` when its optional
startup dependency is absent. Loaded tools keep their individual input and
output schemas and safety annotations; Tasks does not combine unrelated actions
into a generic command tool.

The tools use structured input and output. List-like results, including
`tasks.audit_closes` rows, default to 20 and are bounded at 100;
`tasks.audit_closes` pages with an opaque `cursor` (`truncated` plus
`next_cursor` out) validated against the close history below it, so shared
timestamps cannot skip or repeat rows and a project merge or issue purge
during pagination fails the page with a restart error instead of silently
skewing it. `tasks.show` returns at most 100 comments. Create and
comment require idempotency keys. `tasks.token_create`, recurrence creation,
`tasks.storage_import`, `tasks.lease`, and `tasks.sync_once` are annotated
non-idempotent: the first two mint a new record on every identical retry, a
forced storage import replaces the target again (with a fresh instance
identity when `new_instance` is set), a lease renewal extends the expiry on
every call, and each sync pass re-imports from the provider.
`tasks.lease_steal` acquires first and only force-releases a holder that
denies that acquire, so a retry after a lost response keeps a lease the
startup principal already holds instead of releasing and re-acquiring it.
Destructive tools preserve Tasks' exact
confirmation and revision contracts. `tasks.delete` and `tasks.purge` confirm
against `project#short_id` and then address the daemon by the issue's
immutable UID.

Recurrence patch and delete calls require the current positive `revision` and
send it as `If-Match`. Create calls do not use a revision.

`tasks.create` supports `force_new`. `tasks.claim` supports `force` and returns
the previous owner when the daemon reports one. `tasks.edit` supports field,
owner, priority, relationship, scheduling, and generic metadata changes. An
issue-field or relationship change and a metadata change must use separate
`tasks.edit` calls so one failed request cannot leave a partial edit.

## Scheduling and someday

`tasks.create` and `tasks.edit` have first-class `scheduled_on` and `timezone`
fields. Accepted `scheduled_on` forms are:

- `YYYY-MM-DD`
- `YYYY-MM-DDTHH:MM`
- `YYYY-MM-DDTHH:MM:SS`
- UTC RFC 3339, such as `2026-09-01T22:00:00Z`

Civil date and time values use the supplied IANA timezone. Numeric offsets are
rejected. Use `clear_scheduled_on` or `clear_timezone` when editing.

`tasks.set_schedule` writes the reserved `scheduled_on` metadata key. Pass
`schedule` to set a value or `clear_schedule: true` to remove it.
`tasks.set_deadline` writes `deadline_on`; pass `deadline` or
`clear_deadline: true`. Each pair is mutually exclusive. An optional `revision`
adds the same conditional-write guard as `tasks.set_metadata`. Both tools accept
the same date, local date-time, and UTC-instant forms as `scheduled_on`.

Generic metadata supports the native parking marker:

```json
{"metadata":{"someday":true}}
```

Set the key to JSON `null` to remove it. Do not write `someday=false`. The same
null-removal rule applies to `tasks.set_metadata` and other generic metadata
patches.

## Events, tokens, and federation

`tasks.events` supports immediate `poll` and bounded `wait` modes. It returns a
resume cursor. Wait mode uses the daemon's SSE stream where one stream can
enforce the selected scope. Fixed multi-project allowlists use bounded scoped
polling. A `sync.reset_required` result returns `reset_after_id`, advances
`next_after_id` to that reset cursor, and returns no stale events.

`tasks.token_create` returns the plaintext token once. `tasks.tokens`, status
tools, errors, and later calls never return that secret or its hash. Token
administration requires both the `--all-projects` daemon-wide startup scope and
the explicit `--enable-token-admin` startup capability. A default workspace
server, a one-project server, and a fixed-allowlist server cannot read, create,
or revoke global daemon tokens.

Federation topology changes stay CLI/operator workflows: MCP has no tool to
create an enrollment, read its token, or join a hub as a spoke.
`tasks.federation_status` lists secret-free enrollment records, and
`tasks.federation_enrollment_revoke` can revoke one, but no MCP tool creates,
accepts, or returns enrollment secrets.

Enabling issue synchronization selects which external repository the daemon's
configured GitHub credentials read, so `tasks.sync_update` with
`action: "enable"` requires the `--all-projects` daemon-wide scope. Scoped
servers can still disable the operator-configured binding and run
`tasks.sync_once` against it.

Federation leave exposes `preflight`, `prepare`, and `commit` phases so an
operator can preserve the normal revoke-before-local-teardown order. The phase
is required. A commit without external hub revocation also requires
`COMMIT FEDERATION LEAVE <project>`. The `archive` disposition and
`tasks.federation_rebind` — which routes the replica's enrollment token to the
selected catalog origin — require the `--all-projects` daemon-wide scope.
Quarantine retry and skip require
`RETRY FEDERATION BATCH <id>` or `SKIP FEDERATION BATCH <id>`.

## Host-storage opt-in

JSONL storage access is absent by default. Enable it only on the daemon host:

```sh
ntsk mcp serve --all-projects \
  --storage-root /srv/ntsk/exchange \
  --storage-target restore=restore.db
```

`tasks.storage_export` additionally requires the `--all-projects` daemon-wide
scope even when a `project` filter is supplied: a project-filtered JSONL
export still contains cross-project link rows and unredacted event payload
references that scoped reads deliberately hide.

`--storage-target alias=path-or-DSN` is repeatable. Tool calls select an alias;
they cannot submit a database path or DSN. Artifact paths are relative to the
storage root. Absolute paths, `..`, symlink traversal, directories, and special
files are rejected. Storage operations stay anchored to an open root descriptor
so a directory symlink swap cannot redirect them outside the configured root.
SQLite target paths are also contained by the root.

Export opens the active storage read-only and atomically installs the JSONL
artifact. It cannot use the active SQLite database, its sidecar files, or any
configured SQLite import target as an artifact path. Replacing an existing
non-storage artifact requires `force=true` and
`OVERWRITE ARTIFACT <artifact>`. Export includes deleted records unless
`include_deleted=false` is explicit. Import refuses the active daemon storage.
Active SQLite sidecars cannot be configured as restore targets. Restored SQLite
files use owner-only permissions. Replacing an existing SQLite target requires `force=true` and
`REPLACE STORAGE <alias>`. Force replacement of PostgreSQL storage is not
available through MCP.

## Protocol contract

Tasks delegates protocol negotiation to the official Go MCP SDK. Stateless
clients can use `server/discover`; session clients can use `initialize` and
`notifications/initialized`. JSON-RPC batches are rejected. Each compact JSON
message is limited to 8 MiB.

Tasks advertises tools only, including tool-list changes. It does not advertise prompts, resources, roots,
logging, sampling, subscriptions, or server-to-client requests. Discovery uses
a five-minute private cache hint. Tool execution allows 20 starts per second,
a burst of 20, and at most eight concurrent daemon calls per server process.

Host process control stays outside MCP: daemon lifecycle, the TUI and Web UI,
install/update, database migrations and cutovers, and raw internal replication
endpoints remain CLI or operator workflows.
