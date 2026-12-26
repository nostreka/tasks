package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReady_JSONOutputsShortID pins the JSON wire shape: each ready
// row carries short_id.
func TestReady_JSONOutputsShortID(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	createIssue(t, env, pid, "first")

	out, err := runCmdOutput(t, env, "--workspace", dir, "--json", "ready")
	require.NoError(t, err)
	var got struct {
		Issues []map[string]any `json:"issues"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.NotEmpty(t, got.Issues)
	first := got.Issues[0]
	_, hasShort := first["short_id"]
	assert.True(t, hasShort, "short_id missing from ready row: %v", first)
}

func TestReady_FiltersBlocked(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	blocker := createIssue(t, env, pid, "blocker")
	blocked := createIssue(t, env, pid, "blocked")
	createIssue(t, env, pid, "standalone")
	createLinkViaHTTP(t, env, pid, blocker, "blocks", blocked)

	out := runCLI(t, env, dir, "ready")
	assert.Contains(t, out, "blocker")
	assert.Contains(t, out, "standalone")
	assert.False(t, strings.Contains(out, "blocked"),
		"blocked is hidden while blocker is open")
}

func TestReady_ExcludesParkedMetadata(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	someday := createIssue(t, env, pid, "someday parked")
	future := createIssue(t, env, pid, "future parked")
	falseSomeday := createIssue(t, env, pid, "false someday actionable")
	past := createIssue(t, env, pid, "past scheduled actionable")
	runCLI(t, env, dir, "meta", "set", "--json-value", someday, "someday", "true")
	runCLI(t, env, dir, "meta", "set", future, "scheduled_on", "2100-01-01")
	runCLI(t, env, dir, "meta", "set", "--json-value", falseSomeday, "someday", "false")
	runCLI(t, env, dir, "meta", "set", past, "scheduled_on", "2000-01-01")

	out := runCLI(t, env, dir, "ready")
	assert.NotContains(t, out, "someday parked")
	assert.NotContains(t, out, "future parked")
	assert.Contains(t, out, "false someday actionable")
	assert.Contains(t, out, "past scheduled actionable")
}

func TestReady_RepeatedLabelFiltersRequireEveryLabel(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	alphaOnly := createIssue(t, env, pid, "alpha only")
	alphaBeta := createIssue(t, env, pid, "alpha beta")
	runCLI(t, env, dir, "label", "add", alphaOnly, "alpha")
	runCLI(t, env, dir, "label", "add", alphaBeta, "alpha")
	runCLI(t, env, dir, "label", "add", alphaBeta, "beta")

	out := runCLI(t, env, dir, "ready", "--label", "alpha", "--label", "beta")
	assert.Contains(t, out, "alpha beta")
	assert.NotContains(t, out, "alpha only")
}

func TestReady_RepeatedNoLabelFiltersExcludeEveryLabel(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	alpha := createIssue(t, env, pid, "alpha candidate")
	beta := createIssue(t, env, pid, "beta candidate")
	createIssue(t, env, pid, "plain candidate")
	runCLI(t, env, dir, "label", "add", alpha, "alpha")
	runCLI(t, env, dir, "label", "add", beta, "beta")

	out := runCLI(t, env, dir, "ready", "--no-label", "alpha", "--no-label", "beta")
	assert.Contains(t, out, "plain candidate")
	assert.NotContains(t, out, "alpha candidate")
	assert.NotContains(t, out, "beta candidate")
}

func TestReady_AgentOutputRowsOmitAbsentOwner(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	createIssue(t, env, pid, "ready unowned")

	out := runCLI(t, env, dir, "--agent", "ready")

	assert.Contains(t, out, "OK ready count=1\n")
	assert.Contains(t, out, `title="ready unowned"`)
	assert.NotContains(t, out, "owner=")
}

// TestReady_AgentAllEmitsKVRows pins the agent-mode contract for the global
// path: `--agent ready --all` emits the structured `OK ready count=N` header
// plus one kv row per issue whose issue field is the qualified
// "<project>#<short_id>" ref — never the human glyph rows.
func TestReady_AgentAllEmitsKVRows(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	sid := createIssue(t, env, pid, "agent all row")

	out, err := runCmdOutput(t, env, "--workspace", dir, "--agent", "ready", "--all")
	require.NoError(t, err)

	assert.Contains(t, out, "OK ready count=1\n")
	assert.Contains(t, out, "- issue=ntsk#"+sid)
	assert.Contains(t, out, `title="agent all row"`)
	assert.NotContains(t, out, "○ ", "agent mode must not emit human glyph rows")
	assert.NotContains(t, out, "Ready:", "agent mode must not emit the human footer")
}

// TestReady_AgentAllRowCarriesPriorityAndOmitsAbsentOwner pins the field set
// on --all agent rows: priority is rendered when set, owner is omitted when
// absent (same optional-field idiom as the project-scoped agent path).
func TestReady_AgentAllRowCarriesPriorityAndOmitsAbsentOwner(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	postJSON[map[string]any](t, env.URL+"/api/v1/projects/"+itoa(pid)+"/issues",
		map[string]any{"actor": "tester", "title": "urgent fix", "priority": int64(1)})

	out, err := runCmdOutput(t, env, "--workspace", dir, "--agent", "ready", "--all")
	require.NoError(t, err)

	assert.Contains(t, out, "priority=1")
	assert.NotContains(t, out, "owner=")
}

// TestReady_AgentRowEmitsLabels pins that ready agent rows carry a
// labels= field when the issue has labels. Per the agent stability
// contract (docs/reference/agent-output.md) field order is part of the
// contract and new fields append to the line, so labels goes AFTER the
// pre-existing issue/priority/owner/title fields.
func TestReady_AgentRowEmitsLabels(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	ref := createIssue(t, env, pid, "labeled ready")
	runCLI(t, env, dir, "label", "add", ref, "bug")
	runCLI(t, env, dir, "label", "add", ref, "epic")

	out := runCLI(t, env, dir, "--agent", "ready")

	assert.Contains(t, out,
		`- issue=`+ref+` title="labeled ready" labels=bug,epic`,
		"labels append after the existing fields, order-stable")
}

// TestReady_AgentAllRowEmitsLabels pins the same appended labels= field
// on the --all agent path.
func TestReady_AgentAllRowEmitsLabels(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	ref := createIssue(t, env, pid, "labeled global ready")
	runCLI(t, env, dir, "label", "add", ref, "epic")

	out, err := runCmdOutput(t, env, "--workspace", dir, "--agent", "ready", "--all")
	require.NoError(t, err)

	assert.Contains(t, out,
		`- issue=ntsk#`+ref+` title="labeled global ready" labels=epic`,
		"labels append after the existing fields, order-stable")
}

func TestReady_UnownedAndOwnerMutualExclusion(t *testing.T) {
	env, dir := setupCLIEnv(t)
	resetFlags(t)
	_, err := runCLICapture(t, env, dir, "ready", "--unowned", "--owner", "alice")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mutually exclusive")
}

func TestReady_AllFlagJSONIncludesProjectName(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	createIssue(t, env, pid, "first")

	out, err := runCmdOutput(t, env, "--workspace", dir, "--json", "ready", "--all")
	require.NoError(t, err)
	var got struct {
		Issues []map[string]any `json:"issues"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.NotEmpty(t, got.Issues)
	first := got.Issues[0]
	_, hasProject := first["project_name"]
	assert.True(t, hasProject, "project_name missing from --all JSON row: %v", first)
}

func TestReady_AllAndProjectAreMutuallyExclusive(t *testing.T) {
	env, dir, _ := setupCLIWorkspace(t)

	_, err := runCmdOutput(t, env, "--workspace", dir,
		"--project", "anything", "ready", "--all")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mutually exclusive")
}

// TestReady_HumanFooterAbsentUnderQuiet pins that --quiet suppresses the
// ready footer even when rows were printed.
func TestReady_HumanFooterAbsentUnderQuiet(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	createIssue(t, env, pid, "alpha")

	out := runCLI(t, env, dir, "--quiet", "ready")

	assert.NotContains(t, out, "Ready:")
	assert.NotContains(t, out, "Status: ○ open")
}

// TestReady_HumanFooterShowsShowingWhenTruncated pins that when the
// returned page is exactly --limit rows, the scoped ready footer swaps
// "Ready:" for "Showing:" so the summary doesn't misread as a full count
// of ready issues.
func TestReady_HumanFooterShowsShowingWhenTruncated(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	for _, title := range []string{"alpha", "beta", "gamma"} {
		createIssue(t, env, pid, title)
	}

	out := runCLI(t, env, dir, "ready", "--limit", "2")

	assert.Contains(t, out, "Showing: 2 ready issues with no active blockers")
	assert.NotContains(t, out, "Ready:")
}

// TestReady_AllHumanFooterShowsShowingWhenTruncated pins the --all path's
// truncation wording, mirroring the scoped-project case above.
func TestReady_AllHumanFooterShowsShowingWhenTruncated(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	for _, title := range []string{"alpha", "beta", "gamma"} {
		createIssue(t, env, pid, title)
	}

	out, err := runCmdOutput(t, env, "--workspace", dir, "ready", "--all", "--limit", "2")
	require.NoError(t, err)

	assert.Contains(t, out, "Showing: 2 ready issues with no active blockers")
	assert.NotContains(t, out, "Ready:")
}

func TestReady_AllAcceptsFilterFlags(t *testing.T) {
	// --all composes with the scoped filters: cross-project queue views like
	// "every unowned issue labeled X anywhere" are the point of the flag.
	env, dir, pid := setupCLIWorkspace(t)
	createIssue(t, env, pid, "alpha")

	out, err := runCmdOutput(t, env, "--workspace", dir, "ready", "--all", "--unowned")
	require.NoError(t, err)
	assert.Contains(t, out, "alpha")

	out, err = runCmdOutput(t, env, "--workspace", dir, "ready", "--all", "--label", "no-such-label")
	require.NoError(t, err)
	assert.NotContains(t, out, "alpha")

	out, err = runCmdOutput(t, env, "--workspace", dir, "ready", "--all", "--no-label", "no-such-label")
	require.NoError(t, err)
	assert.Contains(t, out, "alpha")

	out, err = runCmdOutput(t, env, "--workspace", dir, "ready", "--all", "--owner", "somebody-else")
	require.NoError(t, err)
	assert.NotContains(t, out, "alpha")
}

// TestReady_HumanOutput checks that API fields reach the shared renderer.
// Exact row and footer layout is pinned in render_test.go.
func TestReady_HumanOutput(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	postJSON[map[string]any](t, env.URL+"/api/v1/projects/"+itoa(pid)+"/issues",
		map[string]any{"actor": "tester", "title": "urgent fix", "priority": int64(1), "labels": []string{"bug"}})

	out := runCLI(t, env, dir, "ready")

	assert.Regexp(t, `(?m)^○ \S+  • P1  \[bug\] urgent fix `, out)
	assert.Contains(t, out, "Ready: 1 issue with no active blockers")
	assert.NotContains(t, out, "● blocked")
}

// TestReady_AllHumanOutput covers the separate --all path, which must span
// projects from a bound workspace and qualify every ref.
func TestReady_AllHumanOutput(t *testing.T) {
	env, dir, pid := setupCLIWorkspace(t)
	other, err := env.DB.CreateProject(t.Context(), "spoke-project")
	require.NoError(t, err)
	local := createIssue(t, env, pid, "local work")
	postJSON[map[string]any](t, env.URL+"/api/v1/projects/"+itoa(other.ID)+"/issues",
		map[string]any{"actor": "tester", "title": "urgent fix", "priority": int64(1), "labels": []string{"epic"}})

	out, err := runCmdOutput(t, env, "--workspace", dir, "ready", "--all")
	require.NoError(t, err)

	assert.Contains(t, out, "○ ntsk#"+local)
	assert.Regexp(t, `(?m)^○ spoke-project#\S+ +• P1  \[epic\] urgent fix `, out)
	assert.Contains(t, out, "Ready: 2 issues with no active blockers")
}
