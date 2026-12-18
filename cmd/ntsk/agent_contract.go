package main

// agentsBlockBegin and agentsBlockEnd delimit the section ntsk manages inside
// an agent guidance file. They let init refresh ntsk's guidance in place across
// re-runs without disturbing anything else a project keeps in that file.
const (
	agentsBlockBegin = "<!-- BEGIN NTSK (managed by `ntsk init --with-agents`) -->"
	agentsBlockEnd   = "<!-- END NTSK -->"
)

// agentContractText is the canonical marker-free briefing shared by dynamic
// session injection and repository-managed agent guidance.
const agentContractText = "Tasks is the system of record for intent.\n\n" +
	"- Never `ntsk delete` or `ntsk purge` without explicit user authorization.\n\n" +
	`~~~dot
digraph ntsk {
  rankdir=TB; node [shape=box];

  arrive   [shape=diamond label="Work arrives"];
  search   [label="Search first; reuse an open issue\nor create one"];
  route    [shape=diamond label="Work it, or delegate it?"];

  subgraph cluster_work {
    label="Working a ntsk-tracked issue";
    claim  [label="On claim or start, mark it actively tracked:\nntsk meta set <ref> work.attention ok\nIn-flight work becomes visible to coordinators\nand dashboards from the moment it is grabbed."];
    branch [label="If the work happens on a dedicated branch, stamp it once:\nntsk meta set <ref> work.branch <branch>\nor bind at creation:\nntsk create ... --meta work.branch=<branch> --idempotency-key <key>"];
    live   [label="Keep your live state truthful on the issue:\nntsk meta set <ref> work.attention stuck|needs-human|ok\nwith a one-line ntsk meta set <ref> work.attention_msg \"<why>\"\nRaise stuck when you cannot proceed, needs-human when you want\ninput or review (you may keep working), and clear back to ok\nwhen unblocked."];
    claim -> branch -> live;
  }

  subgraph cluster_delegate {
    label="Delegating work as separate issues (fan-out/join)";
    fanout [label="Create each delegated child with\n--parent <epic-or-coordinating-issue>,\n--meta work.branch=..., and an idempotency key;\ncapture refs from --json (.issue.short_id).\nAdd dependency links only for actual prerequisites."];
    join   [label="Join with ntsk wait <refs> --until attention --any\nMatches needs-human or stuck; a close also completes the wait,\nand the reported reason distinguishes which. Use --timeout so a\nwrapper can tell timeout from satisfaction."];
    coord  [label="As coordinator you read work.* —\nyou never write it on issues you delegated."];
    fanout -> join -> coord;
  }

  done     [shape=diamond label="Verified complete?"];
  close    [label="ntsk close <ref> --done\nwith a message and evidence"];
  review   [label="ntsk label add <ref> needs-review\nplus a comment on what remains"];
  park     [shape=diamond label="Park it?"];
  schedule [label="ntsk schedule <ref> <date-or-time>\nsets scheduled_on; clear with -"];
  someday  [label="ntsk meta set <ref> someday true --json-value\nclear with ntsk meta unset <ref> someday"];

  arrive -> search -> route;
  route -> claim   [label="work it"];
  route -> fanout  [label="delegate it"];
  route -> park    [label="record only"];
  live  -> done;
  coord -> done;
  done -> close    [label="yes"];
  done -> park     [label="no, stopping"];
  park -> schedule [label="start date known"];
  park -> someday  [label="no date"];
  park -> review   [label="no"];

  always [shape=note label="Always: one writer per key. work.* on closed issues is meaningless —\nnever write it there, ignore it when reading. Never end a session with\nthe signal stale: before stopping, either close the issue or set the\nattention pair to reflect the hand-off."];

  relationships [shape=note label="Relationships: Parent links express containment and roll-up only;\nthey do not gate readiness, and a parent cannot close with open children.\nUse --blocks <dependent> / --blocked-by <prerequisite>\nonly for real prerequisites; those links gate ntsk ready.\nUse --related <ref> for context only.\nntsk wait observes state; it does not require a dependency edge."];

  gate [shape=note label="A future scheduled_on or someday=true keeps an issue\nout of ready and next. ntsk deadline <ref> <date-or-time>\nsets deadline_on, which never gates either."];
}
~~~
`

// agentsManagedBlock returns the full marker-delimited block ntsk writes.
func agentsManagedBlock() string {
	return agentsBlockBegin + "\n" + agentContractText + agentsBlockEnd
}
