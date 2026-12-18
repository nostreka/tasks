package jsonl_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/nostreka/tasks/internal/db"
	"github.com/nostreka/tasks/internal/db/pgstore"
	"github.com/nostreka/tasks/internal/jsonl"
	"github.com/nostreka/tasks/internal/testenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoundtripRichDatabaseAcrossPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("requires postgres testcontainer")
	}
	ctx := context.Background()
	fixture := buildRichJSONLFixture(t)
	sourceJSONL := exportToBuffer(ctx, t, fixture.DB)

	dsn, cleanup := testenv.NewPostgresContainer(t, ctx)
	t.Cleanup(cleanup)
	postgresStore, err := pgstore.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, postgresStore.Close()) })
	require.NoError(t, jsonl.Import(ctx, bytes.NewReader(sourceJSONL.Bytes()), postgresStore))

	var postgresJSONL bytes.Buffer
	require.NoError(t, jsonl.Export(ctx, postgresStore, &postgresJSONL,
		jsonl.ExportOptions{IncludeDeleted: true}))
	assert.Equal(t, replayWireRecordsWithoutSequences(t, sourceJSONL.Bytes()),
		replayWireRecordsWithoutSequences(t, postgresJSONL.Bytes()))

	roundTripped := openImportTargetDB(t)
	require.NoError(t, jsonl.Import(ctx, bytes.NewReader(postgresJSONL.Bytes()), roundTripped))
	assertRoundtripTableCounts(t, fixture.DB, roundTripped)
	assertSearchResultsMatch(t, fixture.DB, roundTripped, fixture.Project.ID, "orchid")
	assertSearchResultsMatch(t, fixture.DB, roundTripped, fixture.Project.ID, "watermelon")
	assertSearchResultsMatch(t, fixture.DB, roundTripped, fixture.Project.ID, "soft")

	// A PostgreSQL identity column does not advance when rows arrive with
	// OVERRIDING SYSTEM VALUE, so an imported catalog leaves the sequence at
	// zero unless replay reconciles it; the next create would then collide on
	// the primary key. Runs last so it perturbs no exported artifact above.
	postImport, _, err := postgresStore.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "post-import-group", Actor: "tester",
	})
	require.NoError(t, err, "creating a metaproject after import must not collide")
	assert.Greater(t, postImport.ID, int64(1),
		"imported metaproject IDs must leave the identity sequence above them")
}

func replayWireRecordsWithoutSequences(t *testing.T, data []byte) []string {
	t.Helper()
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var records []string
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var envelope struct {
			Kind string `json:"kind"`
		}
		require.NoError(t, json.Unmarshal(line, &envelope))
		if envelope.Kind != db.ImportKindSQLiteSequence {
			records = append(records, string(line))
		}
	}
	require.NoError(t, scanner.Err())
	return records
}
