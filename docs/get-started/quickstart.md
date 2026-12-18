# Quickstart

[Install Nostreka Tasks](install.md). Then enter a workspace, bind it to a Tasks project, and create your first issue:

```sh
cd your-repo
ntsk init
ntsk create "fix login race"
ntsk list
ntsk show abc4
```

`ntsk create` prints the issue's short ID. Use that short ID in later commands.
In examples, `abc4` means "replace this with the short ID that ntsk returned".

Close only after the work is complete and verified:

```sh
ntsk close abc4 --done \
  --message "Fixed the login callback race and verified the browser test passes." \
  --commit <sha>
```

Open the TUI when a human wants to browse or triage:

```sh
ntsk tui
```

Pass an issue ref to open its detail view directly. The optional ref accepts
the same bare short ID, qualified short ID, and full UID forms as `ntsk show`:

```sh
ntsk tui abc4
```

In the issue list, press `v` to switch between nested and flat views. Nested
view groups children under parents; flat view shows matching issues as peers in
list order, which is useful when recently updated child issues should not be
hidden under a collapsed parent. Switching from flat back to nested starts with
all parents collapsed.

In nested view, `space` or right arrow expands the selected parent, left arrow
collapses it, and `E` toggles every parent in the current list: it expands all
when any parent is collapsed, then collapses all when every parent is already
expanded.

Use `PgUp` and `PgDn` to move by the visible list window. Paging preserves the
cursor's screen row when it lands on the first or final page, then jumps to the
first or last issue only when no further page movement is possible. Press `?`
inside the TUI for the full keybinding list.

## Initialize a workspace

```sh
ntsk init
```

`ntsk init` writes `.ntsk.toml` with a project binding. In a git workspace,
ntsk derives the default project name from the git remote and keeps config
discovery within that repository. A `.ntsk.toml` above the git root does not
bind the repository. For a non-git workspace or an explicit shared project
name:

```sh
ntsk init --project product
```

Commit `.ntsk.toml` when multiple agents, clones, or worktrees should resolve
to the same ntsk project. The file is intentionally secret-free.

When a Tasks project is not tied to a repository workspace, create it directly
in the daemon instead:

```sh
ntsk projects create example-project
```

This creates or returns the named project without writing `.ntsk.toml`,
`.gitignore`, or agent guidance files. Use `ntsk init` later only for
workspaces that should resolve to that project automatically.

To also drop a short ntsk briefing where coding agents look for it, pass
`--with-agents`:

```sh
ntsk init --with-agents
```

This writes a marker-delimited block where coding agents look for workspace
guidance, pointing them at `ntsk quickstart` and the close discipline. If
`AGENTS.md` and/or a real, non-symlinked `CLAUDE.md` already exist, ntsk
refreshes each of those files. If neither exists, ntsk creates `AGENTS.md`. The
block is idempotent: re-running refreshes ntsk's section in place and leaves the
rest of each file untouched. The flag is off by default, so a plain `ntsk init`
still writes only `.ntsk.toml`.

If `AGENTS.md` (or a real, non-symlinked `CLAUDE.md`) still carries a Beads
integration block — common when migrating off Beads — ntsk refuses to edit it in
place. It leaves the original untouched and writes a `<file>.ntsk-proposed`
sidecar with the Beads block removed and ntsk's block added. Review the sidecar,
then move `<file>.ntsk-proposed` over the original to adopt it, or delete it to
keep the original. ntsk prints where the sidecar landed. For safety, a symlinked
`AGENTS.md` is refused before it is read; replace it with a regular file before
using `--with-agents`.

## Create and inspect issues

```sh
ntsk create "fix login race" \
  --body "Safari can double-submit the callback." \
  --label auth \
  --owner alice \
  --priority 1

ntsk list
ntsk show abc4
ntsk comment abc4 --body "Reproduced on macOS."
```

Priorities run from `0` to `4`; `0` is highest. Omit priority when it is not
useful.

Set a schedule, deadline, or undated parking marker with these commands:

```sh
ntsk schedule abc4 2026-09-01T09:30
ntsk deadline abc4 2026-09-01T17:00
ntsk meta set abc4 someday true --json-value
```

A future `scheduled_on` value and `someday=true` keep the issue out of `ready`
and `next`. A deadline does not. Clear these values with `ntsk schedule abc4 -`,
`ntsk deadline abc4 -`, and `ntsk meta unset abc4 someday`.

Human `ntsk list` output groups fetched children beneath their fetched parents
with tree connectors. A child remains a top-level row when its parent is outside
the active filters or `--limit` result, so filtering never hides a matching
issue. JSON and agent output preserve the API's flat order for scripts.

## Use relationships

Relationships are attached to `ntsk create` and `ntsk edit`. They are framed
from the issue being created or edited:

```sh
ntsk create "ship callback fix" --blocked-by abc4
ntsk edit abc4 --blocks d4ex
ntsk edit d4ex --related j7m2
```

Meanings:

| Relationship | Meaning |
| --- | --- |
| `--parent <ref>` | This issue is part of a larger issue. |
| `--blocks <ref>` | This issue must finish before the target can proceed. |
| `--blocked-by <ref>` | The target must finish before this issue can proceed. |
| `--related <ref>` | Useful context, with no ordering constraint. |

`--parent` is at most one and replaces the existing parent on edit. The other
relationship flags are repeatable.

## Find ready work

`ntsk next` chooses the highest-priority open issue with no open predecessor
blocking it:

```sh
ntsk next
ntsk next --unowned --label backend
```

Lower numeric priorities win, explicitly prioritized issues beat unprioritized
ones, and ties preserve ready-list order. Use `ntsk ready` when you want to
inspect the queue instead of choosing one issue:

```sh
ntsk ready
ntsk ready --unowned
ntsk ready --label backend --no-label blocked
```

Use `ntsk claim` in multi-agent work:

```sh
ntsk claim abc4
```

The claim fails if another actor already owns the issue unless `--force` is
used.

## Set actor identity

Actor precedence is:

```text
--as > $NTSK_AUTHOR > $USER > git config user.name > anonymous
```

For an agent session:

```sh
export NTSK_AUTHOR=codex-wesm-laptop
ntsk whoami
```

## Output modes

Use human output at a terminal. Use `--agent` for concise logs that are easy for
coding agents to quote. Use `--json` only when a script needs the full response:

```sh
ntsk list --agent
ntsk list --json | jq .
```

`--format human|json|agent` is equivalent to the dedicated switches. For agent
harness injection, `ntsk quickstart --format contract` prints the shorter
canonical managed briefing without mutating the workspace; see
[Agent contract output](../reference/cli.md#agent-contract-output).

## Close with evidence

Closing asserts completion. If work is incomplete, add context instead:

```sh
ntsk label add abc4 needs-review
ntsk comment abc4 --body "Attempted the schema change; migration test still fails."
```

When work is done, close with a reason, a substantive message, and evidence:

```sh
ntsk close abc4 --done \
  --message "Fixed Safari callback double-submit; verified the browser regression test passes." \
  --commit <sha> \
  --test "go test ./e2e -run TestCallback"
```

Other close reasons are `--wontfix`, `--duplicate-of <ref>`,
`--superseded-by <ref>`, and `--audit-no-change`.

Close issues as soon as each one is complete and verified. Do not save a batch
of sibling closes for the end of a run. By default the daemon allows sibling
close bursts when each close carries valid evidence and a substantive message.
Successful CLI closes print a reminder that each close is a completion claim
and that the message and evidence should be specific to the issue.
