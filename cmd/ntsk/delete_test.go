package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDelete_PromptNamesIssueAndNeedsOneYes(t *testing.T) {
	stubIsTTY(t, true)
	f := newCLIFixture(t)
	short := createIssueViaHTTP(t, f.env, f.dir, "to be deleted")

	f.cmd.SetIn(strings.NewReader("\n"))
	ce := requireCLIError(t, f.execute("delete", short), ExitConfirm)
	assert.Equal(t, "delete cancelled", ce.Message)
	assert.Contains(t, f.buf.String(), "Delete ntsk#"+short+` "to be deleted"?`)

	f.cmd.SetIn(strings.NewReader("y\n"))
	require.NoError(t, f.execute("delete", short))
	assert.Contains(t, f.buf.String(), "ntsk#"+short+" deleted (use `ntsk restore ntsk#"+short+"` to undo)")
}

func TestDelete_ForceOrConfirmAloneIsEnoughWithoutTTY(t *testing.T) {
	stubIsTTY(t, false)
	f := newCLIFixture(t)
	forced := createIssueViaHTTP(t, f.env, f.dir, "forced")
	confirmed := createIssueViaHTTP(t, f.env, f.dir, "confirmed")

	require.NoError(t, f.execute("delete", forced, "--force"))
	resetFlags(t)
	out := runCLI(t, f.env, f.dir, "delete", confirmed, "--confirm", "DELETE ntsk#"+confirmed)
	assert.Contains(t, out, "deleted")
}

func TestDelete_ForceWithConfirmSoftDeletes(t *testing.T) {
	f := newCLIFixture(t)
	short := createIssueViaHTTP(t, f.env, f.dir, "to be deleted")

	require.NoError(t, f.execute("delete", short, "--force", "--confirm", "DELETE ntsk#"+short))
	assert.Contains(t, f.buf.String(), "deleted")
}

func TestDelete_AgentOutput(t *testing.T) {
	env, dir, _ := setupCLIWorkspace(t)
	short := createIssueViaHTTP(t, env, dir, "to be deleted")

	out := runCLI(t, env, dir, "--agent", "delete", short, "--force", "--confirm", "DELETE ntsk#"+short)

	assert.Regexp(t, `(?m)^OK delete \S+`, out)
	assert.Contains(t, out, "Status: deleted")
	assert.NotContains(t, out, "Status: open")
	assert.Contains(t, out, "Undo: ntsk restore ntsk#"+short+" --agent")
}

func TestDelete_AgentUndoUsesQualifiedRef(t *testing.T) {
	resetFlags(t)
	flags.Mode = outputAgent
	var buf bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&buf)
	body := []byte(`{"issue":{"short_id":"abc4","qualified_id":"other#abc4","title":"to be deleted","status":"open"},"changed":true}`)

	require.NoError(t, printDestructive(cmd, "other#abc4", "delete", body))

	out := buf.String()
	assert.Contains(t, out, "Undo: ntsk restore other#abc4 --agent")
	assert.NotContains(t, out, "Undo: ntsk restore abc4 --agent")
}

func TestDelete_AgentUndoQuotesQualifiedRefForShell(t *testing.T) {
	resetFlags(t)
	flags.Mode = outputAgent
	var buf bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&buf)
	body := []byte(`{"issue":{"short_id":"abc4","qualified_id":"Tasks Tracker#abc4","title":"to be deleted","status":"open"},"changed":true}`)

	require.NoError(t, printDestructive(cmd, "Tasks Tracker#abc4", "delete", body))

	out := buf.String()
	assert.Contains(t, out, "Undo: ntsk restore 'Tasks Tracker#abc4' --agent")
	assert.NotContains(t, out, "Undo: ntsk restore Tasks Tracker#abc4 --agent")
}

func TestDelete_ConfirmMismatchIsExit6(t *testing.T) {
	f := newCLIFixture(t)
	short := createIssueViaHTTP(t, f.env, f.dir, "to be deleted")

	err := f.execute("delete", short, "--force", "--confirm", "DELETE wrong")
	ce := requireCLIError(t, err, ExitConfirm)
	assert.True(t, strings.Contains(ce.Code, "confirm_mismatch"))
}

// An unset variable in a script must not turn --confirm into a no-op.
func TestDelete_EmptyConfirmIsRejected(t *testing.T) {
	f := newCLIFixture(t)
	short := createIssueViaHTTP(t, f.env, f.dir, "kept")

	ce := requireCLIError(t, f.execute("delete", short, "--force", "--confirm", ""), ExitConfirm)
	assert.Equal(t, "confirm_required", ce.Code)
}

func TestDelete_NoTTYWithoutFlagsIsConfirmRequired(t *testing.T) {
	stubIsTTY(t, false)
	f := newCLIFixture(t)
	short := createIssueViaHTTP(t, f.env, f.dir, "to be deleted")

	ce := requireCLIError(t, f.execute("delete", short), ExitConfirm)
	assert.Equal(t, "confirm_required", ce.Code)
	assert.Contains(t, ce.Message, "--force")
}
