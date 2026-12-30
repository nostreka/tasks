---
last_edited: 2026-08-27
---

# Agent workflows

ntsk is designed to survive the parts of agent work that chat does not: context
compaction, multiple workers, incomplete attempts, and close discipline.

## Session start

Run from the workspace, or pass `--workspace`:

```sh
ntsk quickstart
ntsk list --agent
```

Set actor identity once:

```sh
export NTSK_AUTHOR=agent-a
ntsk whoami --agent
```

When `SESZAT_THREAD_ID` is set, successful `claim`, `comment` and `close`
commands append that thread ID once to the `seszat.threads` metadata array.
If the link cannot be saved, the CLI warns on stderr. The action has already
succeeded. `claim`, `create` and metadata writes also send the thread ID in the
`X-Seszat-Thread-Id` header, so that a proxy in front of the ledger can check
them. The daemon ignores it.

Default to `--agent` for ordinary reads and mutations in agent logs. Use
`--json` only when the script needs full structured data.

Agent harnesses can load ntsk's shorter managed briefing dynamically without
changing a repository:

```sh
ntsk quickstart --format contract
# Equivalent alias; selectors are available for user-local integrations.
ntsk agent-instructions --format contract --workspace /path/to/workspace
```

Contract output is marker-free, has no terminal framing, works without an
initialized workspace, and performs no workspace mutation. It comes from the
same canonical body that `ntsk init --with-agents` writes, so static and
session-injected guidance stay aligned.

To make a workspace self-documenting for agents, run `ntsk init --with-agents`
once. It writes a marker-delimited ntsk briefing into existing real `AGENTS.md`
and `CLAUDE.md` files, or creates `AGENTS.md` when neither exists. The block
points back at `ntsk quickstart` and carries short planning-date and `work.*`
conventions (see
[agent orchestration](../operations/agent-orchestration.md)); re-running
refreshes only ntsk's block, so a repo initialized before that section shipped
gains it on the next run. If a target file still carries a Beads integration
block, ntsk leaves it untouched
and writes a `<file>.ntsk-proposed` sidecar to adopt or discard — see
[`--with-agents`](../get-started/quickstart.md#initialize-a-workspace). If
`AGENTS.md` is a symlink, ntsk refuses to manage it before reading the target;
replace it with a regular file before using `--with-agents`.

The generated block gives agents exact commands for native planning state:

```sh
# A future schedule parks work until its gate opens.
ntsk schedule <ref> <date-or-time>
ntsk schedule <ref> -

# A deadline does not park work.
ntsk deadline <ref> <date-or-time>
ntsk deadline <ref> -

# Someday parks work with no date. Remove the key to return it to the queue.
ntsk meta set <ref> someday true --json-value
ntsk meta unset <ref> someday
```

Guidance files produce tendency, not contract: an agent can still end a session
without updating its issue. For Claude Code workspaces,
`ntsk init --with-hooks` additionally installs the
[attention harness hooks](../operations/agent-orchestration.md#keep-attention-truthful-with-hooks)
as two command-hook lifecycle entries: `SessionStart` runs `ntsk attention-hook
start` for new, resumed, and cleared sessions (but not context compaction), and
`SessionEnd` runs `ntsk attention-hook end` only for terminal exits rather
than clear/resume transitions. Both use the
launcher-provided `NTSK_REF` and intentionally do nothing when it is absent.

For Codex CLI workspaces, `ntsk init --with-codex-hooks` installs two
`SessionStart` hooks in `.codex/hooks.json`. One injects the canonical agent
contract on startup, resume, clear, and context compaction. The other runs
`ntsk attention-hook start` on startup, resume, and clear (but not compaction),
using the same launcher-provided `NTSK_REF`. Codex has no stable session-end
hook event yet, so pair the attention hook with a launcher wrapper that runs
`ntsk attention-hook end` after the Codex invocation exits — see
[agent orchestration](../operations/agent-orchestration.md#keep-attention-truthful-with-hooks)
for the recipe.

## Use Tasks through MCP

Agents with an MCP client can start Tasks as a stdio server bound to the current
workspace's project:

```sh
ntsk mcp serve
```

Clients that cannot launch a stdio subprocess can connect through Streamable
HTTP. The listener requires an environment-sourced bearer token:

```sh
export NTSK_MCP_HTTP_TOKEN='<random bearer token>'
ntsk mcp serve \
  --http 127.0.0.1:8080 \
  --http-token-env NTSK_MCP_HTTP_TOKEN
```

The server starts with 14 section loaders. An agent loads only the detailed
issue, project, administration, automation, or event tools needed for its task.
Pass `--workspace` or `--project` for an explicit project, `--projects` for a
fixed allowlist, or `--all-projects` to use every project visible to the
selected daemon. The actor stays fixed at startup. See the [MCP
reference](../reference/mcp.md) for transport configuration and exact schemas.

## Search before creating

```sh
ntsk search "login race" --agent
```

If no existing issue fits, create with an idempotency key:

```sh
ntsk create "fix login race" \
  --body "Observed double-submit in Safari callback." \
  --idempotency-key "login-race-2026-05-31" \
  --agent
```

Prefer updating existing issues over opening duplicates:

```sh
ntsk show abc4 --agent
ntsk comment abc4 --body "Found another reproduction path." --agent
ntsk label add abc4 safari --agent
ntsk edit abc4 --blocks d4ex --agent
```

## Claim work

In multi-agent environments, choose one unowned ready issue and claim it:

```sh
ntsk next --unowned --agent
ntsk claim abc4 --agent
```

`next` applies the shared priority rules and returns at most one candidate. The
claim fails if another actor already claimed the issue; treat that as a
coordination signal and run `next` again.

Use `ready` when you want to inspect a filtered queue instead of choosing one
issue:

```sh
ntsk ready --unowned --label bug --no-label blocked --agent
```

Use the global list when waiting or blocked work must stay visible across
projects. Unlike `ready`, `list` does not remove issues with active blockers:

```bash
ntsk list --all --status open --label handoff --no-label parked --agent
```

Release ownership only when you are intentionally giving the work back:

```sh
ntsk unassign abc4 --comment "Releasing; blocked on missing test fixture." --agent
```

## Keep durable notes

Record decisions, partial attempts, and remaining work in comments:

```sh
ntsk comment abc4 --body "Verified the daemon rejects public IP listeners; docs still need hosted-mode wording." --agent
```

This is especially important before a long pause, context compaction, or
handoff to another agent.

## Use relationships deliberately

Create child work under a parent issue:

```sh
ntsk create "docs: rewrite CLI reference" --parent y04r --agent
```

Connect ordering with `--blocks` or `--blocked-by`, not comments:

```sh
ntsk edit cli-ref --blocked-by scaffold --agent
```

Use `--related` only for context.

## Close only when verified

Do not close because work was attempted. Close only when the requested work is
complete and freshly verified:

```sh
SHA=$(git rev-parse HEAD)
ntsk close abc4 --done \
  --message "Updated the CLI reference and verified docs-check passes." \
  --commit "$SHA" \
  --test "make docs-check" \
  --agent
```

Close each issue as soon as its work is verified, not in a batch at the end of a
run. By default the daemon allows sibling close bursts when each close carries
valid evidence and a substantive message. Operators can enable stricter
burst/prose throttling when they want pacing in addition to evidence checks.
Successful CLI closes also print a reminder that each close is a completion
claim and that the message and evidence should be specific to the issue.
Closing as you finish each issue leaves a better audit trail. See
[Close throttle](../reference/configuration.md#close-throttle).

If work is incomplete:

```sh
ntsk label add abc4 needs-review --agent
ntsk comment abc4 --body "Drafted remote-daemon docs; still need token identity verification." --agent
```

## Poll events during long runs

For periodic polling:

```sh
ntsk events --after 0 --limit 100 --agent
```

Remember the returned cursor and resume from it. If the response says
`reset_required`, discard cached ntsk state and resume from the reset cursor.

For live streams:

```sh
ntsk events --tail --agent
```

Use `--json` for consumers that require newline-delimited JSON.

## Destructive commands

Agents should not run `ntsk delete` or `ntsk purge` unless the user explicitly
asks for that exact operation and issue ref. `delete` is reversible; `purge` is
not.

## Recommended operating loop

1. Read `ntsk quickstart`.
2. Search for existing work.
3. Claim or create one issue.
4. Record the intended approach in a comment for large work.
5. Implement and verify.
6. Commit repository changes.
7. Close the issue with evidence as soon as it is verified.
8. Move to the next ready issue.
