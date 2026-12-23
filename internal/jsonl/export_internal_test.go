package jsonl

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nostreka/tasks/internal/db"
	"github.com/nostreka/tasks/internal/db/sqlitestore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportSnapshotV14FederationEnrollmentPreservesAdoptionMarker(t *testing.T) {
	t.Setenv("NTSK_HOME", t.TempDir())
	ctx := context.Background()
	source, err := sqlitestore.Open(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })
	project, err := source.CreateProject(ctx, "hub")
	require.NoError(t, err)
	_, err = source.ExecContext(ctx, `
		INSERT INTO federation_enrollments(
			token_hash, spoke_instance_uid, project_id, capabilities, bound_actor,
			allow_adoption_snapshot_authors
		)
		VALUES(?, ?, ?, 'pull,push', 'tester', 1)`,
		strings.Repeat("c", 64), "01HZZZZZZZZZZZZZZZZZZZZZ04", project.ID)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, exportSnapshot(ctx, source, &out, ExportOptions{}))

	assert.Contains(t, out.String(), `"allow_adoption_snapshot_authors":true`)
	assert.Contains(t, out.String(), `"bound_actor":"tester"`)
}

func TestExportSnapshotCarriesExternalRootStateWithoutLiveClaim(t *testing.T) {
	t.Setenv("NTSK_HOME", t.TempDir())
	ctx := context.Background()
	source, err := sqlitestore.Open(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })
	project, err := source.CreateProject(ctx, "spoke-project")
	require.NoError(t, err)
	issue, _, err := source.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: project.ID, Title: "Portable root", Author: "tester",
	})
	require.NoError(t, err)
	frontier := time.Date(2026, 8, 20, 9, 0, 0, 0, time.UTC)
	binding, _, err := source.CreateExternalRootBinding(ctx, db.CreateExternalRootBindingParams{
		ProjectID: project.ID, IssueID: issue.ID, ConnectorInstance: "connector-one",
		ExternalRootKey: "root-one", ExternalAccountKey: "account-one",
		Actor: "tester", ReceiveCommentsAfter: frontier,
	})
	require.NoError(t, err)
	mapping, err := source.UpsertExternalFieldMapping(ctx, db.ExternalFieldMappingParams{
		ConnectorInstance: "connector-one", KataField: "scheduled_on",
		ExternalFieldID: "field-one", ExternalFieldName: "Schedule",
		AcceptedKinds: []string{"date"}, Nullable: true, Writable: true,
		SchemaRevision: "revision-one",
	})
	require.NoError(t, err)
	const claimToken = "live-claim-must-not-export"
	binding, claimed, err := source.ClaimExternalRootBinding(
		ctx, binding.ID, claimToken, frontier.Add(time.Hour), frontier,
	)
	require.NoError(t, err)
	require.True(t, claimed)
	_, _, err = source.UpsertExternalFieldState(ctx, db.ExternalFieldStateParams{
		BindingID: binding.ID, MappingID: mapping.ID, ClaimToken: claimToken,
		Baseline: json.RawMessage(`"2026-08-20"`), At: frontier.Add(time.Hour),
		Actor: "tester",
	})
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, exportSnapshot(ctx, source, &out, ExportOptions{}))

	assert.Contains(t, out.String(), `"kind":"external_field_mapping"`)
	assert.Contains(t, out.String(), `"kind":"external_root_binding"`)
	assert.Contains(t, out.String(), `"kind":"external_field_state"`)
	assert.NotContains(t, out.String(), claimToken)
	assert.NotContains(t, out.String(), `"claim_token"`)
}

func TestExportSnapshotProjectIncludesActiveMappingBeforeStateExists(t *testing.T) {
	t.Setenv("NTSK_HOME", t.TempDir())
	ctx := t.Context()
	source, err := sqlitestore.Open(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })
	project, err := source.CreateProject(ctx, "spoke-project")
	require.NoError(t, err)
	issue, _, err := source.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: project.ID, Title: "Portable root", Author: "tester",
	})
	require.NoError(t, err)
	_, _, err = source.CreateExternalRootBinding(ctx, db.CreateExternalRootBindingParams{
		ProjectID: project.ID, IssueID: issue.ID, ConnectorInstance: "connector-one",
		ExternalRootKey: "root-one", ExternalAccountKey: "account-one",
		Actor: "tester", ReceiveCommentsAfter: time.Date(2026, 8, 20, 9, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	_, err = source.UpsertExternalFieldMapping(ctx, db.ExternalFieldMappingParams{
		ConnectorInstance: "connector-one", KataField: "scheduled_on",
		ExternalFieldID: "field-one", ExternalFieldName: "Schedule",
		AcceptedKinds: []string{"date"}, Nullable: true, Writable: true,
		SchemaRevision: "revision-one",
	})
	require.NoError(t, err)
	_, err = source.UpsertExternalFieldMapping(ctx, db.ExternalFieldMappingParams{
		ConnectorInstance: "connector-unbound", KataField: "deadline_on",
		ExternalFieldID: "field-unbound", ExternalFieldName: "Deadline",
		AcceptedKinds: []string{"instant"}, Nullable: true, Writable: true,
		SchemaRevision: "revision-unbound",
	})
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, exportSnapshot(ctx, source, &out, ExportOptions{
		ProjectID: project.ID, IncludeDeleted: true,
	}))
	envelopes, err := NewDecoder(bytes.NewReader(out.Bytes())).ReadAll(ctx)
	require.NoError(t, err)
	var mappings []db.ExternalFieldMappingExport
	for _, envelope := range envelopes {
		if envelope.Kind != KindExternalFieldMapping {
			continue
		}
		var mapping db.ExternalFieldMappingExport
		require.NoError(t, json.Unmarshal(envelope.Data, &mapping))
		mappings = append(mappings, mapping)
	}
	require.Len(t, mappings, 1)
	assert.Equal(t, "connector-one", mappings[0].ConnectorInstance)
	assert.Equal(t, "field-one", mappings[0].ExternalFieldID)
}

// TestExportSnapshotCarriesMetaprojectsAtCurrentSchema exercises the
// cutover-only exporter's metaproject queries. They are gated on a source at
// schema 27 or later, so today's upgrades (from 26) never reach them — this
// pins the SQL now instead of discovering a typo during the next schema bump's
// live cutover.
func TestExportSnapshotCarriesMetaprojectsAtCurrentSchema(t *testing.T) {
	t.Setenv("NTSK_HOME", t.TempDir())
	ctx := context.Background()
	source, err := sqlitestore.Open(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = source.Close() })

	project, err := source.CreateProject(ctx, "spoke-project")
	require.NoError(t, err)
	issue, _, err := source.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: project.ID, Title: "grouped task", Author: "tester",
	})
	require.NoError(t, err)
	// Seed rows left by older versions without depending on the retired API.
	rawLegacy, err := sql.Open("sqlite", source.Path())
	require.NoError(t, err)
	_, err = rawLegacy.ExecContext(ctx, `
		INSERT INTO metaprojects (id, uid, name, author) VALUES (1, '01ARZ3NDEKTSV4RRFFQ69G5FAV', 'agent-tooling', 'tester');
		INSERT INTO metaproject_members (metaproject_id, issue_uid, author) VALUES (1, ?, 'tester')`, issue.UID)
	require.NoError(t, rawLegacy.Close())
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, exportForCutover(ctx, source, &out, ExportOptions{IncludeDeleted: true}))

	assert.Contains(t, out.String(), `"kind":"metaproject"`)
	assert.Contains(t, out.String(), `"name":"agent-tooling"`)
	assert.Contains(t, out.String(), `"kind":"metaproject_member"`)
	assert.Contains(t, out.String(), `"issue_uid":"`+issue.UID+`"`)

	// Restoring a legacy snapshot must preserve membership until the task is purged.
	target, err := sqlitestore.Open(ctx, filepath.Join(t.TempDir(), "restored.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = target.Close() })
	require.NoError(t, Import(ctx, &out, target))
	var count int
	const query = `SELECT count(*) FROM metaproject_members WHERE issue_uid = ?`
	require.NoError(t, target.QueryRowContext(ctx, query, issue.UID).Scan(&count))
	require.Equal(t, 1, count)
	_, err = target.PurgeIssue(ctx, issue.ID, "tester", nil)
	require.NoError(t, err)
	require.NoError(t, target.QueryRowContext(ctx, query, issue.UID).Scan(&count))
	require.Zero(t, count)
}
