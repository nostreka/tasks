package tasks_test

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/nostreka/tasks"
	"github.com/nostreka/tasks/internal/testenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServicePostgresTransactionFenceRollsBackWithMutation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dsn, cleanup := testenv.NewPostgresContainer(t, ctx)
	t.Cleanup(cleanup)

	controller := &recordingAccessController{}
	controller.transactionFence = func(ctx context.Context, tx tasks.Transaction) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tasks.fence_markers(attempt) VALUES($1)`, 1); err != nil {
			return err
		}
		return tasks.ErrAccessDenied
	}
	service, err := tasks.New(ctx, tasks.Config{
		DSN: dsn, Access: controller,
		Postgres: tasks.PostgresConfig{Schema: "kata", SchemaMode: tasks.PostgresSchemaBootstrap},
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })
	project, err := service.EnsureProject(ctx, tasks.ProjectSpec{
		UID: "01HZNQ7VFPK1XGD8R5MABCD4EX", Name: "example-project",
	})
	require.NoError(t, err)

	inspection, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, inspection.Close()) })
	_, err = inspection.ExecContext(ctx,
		`CREATE TABLE tasks.fence_markers (attempt BIGINT NOT NULL)`)
	require.NoError(t, err)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+
		strconv.FormatInt(project.Project.ID, 10)+"/issues",
		bytes.NewBufferString(`{"actor":"ignored","title":"must roll back"}`))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(tasks.WithPrincipal(request.Context(), tasks.Principal{
		Subject: "user-123", Actor: "Example User",
	}))
	response := httptest.NewRecorder()
	service.Handler().ServeHTTP(response, request)

	assert.Equal(t, http.StatusNotFound, response.Code)
	var markerCount, issueCount int
	require.NoError(t, inspection.QueryRowContext(ctx,
		`SELECT count(*) FROM tasks.fence_markers`).Scan(&markerCount))
	require.NoError(t, inspection.QueryRowContext(ctx,
		`SELECT count(*) FROM tasks.issues WHERE title = $1`, "must roll back").Scan(&issueCount))
	assert.Zero(t, markerCount)
	assert.Zero(t, issueCount)
}
