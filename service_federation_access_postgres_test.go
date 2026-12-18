package tasks_test

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/nostreka/tasks"
	"github.com/nostreka/tasks/internal/testenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServicePostgresFederationAccessFenceRollsBackClaimMutation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dsn, cleanup := testenv.NewPostgresContainer(t, ctx)
	t.Cleanup(cleanup)

	controller := &recordingFederationAccessController{
		decide: func(request tasks.FederationAccessRequest) (tasks.FederationAccessDecision, error) {
			decision := tasks.FederationAccessDecision{}
			if request.Operation.Mutation {
				decision.TransactionFence = func(ctx context.Context, tx tasks.Transaction) error {
					if _, err := tx.ExecContext(ctx,
						`INSERT INTO tasks.federation_fence_markers(attempt) VALUES($1)`, 1); err != nil {
						return err
					}
					return tasks.ErrAccessDenied
				}
			}
			return decision, nil
		},
	}
	service, err := tasks.New(ctx, tasks.Config{
		DSN: dsn,
		Postgres: tasks.PostgresConfig{
			Schema: "kata", SchemaMode: tasks.PostgresSchemaBootstrap,
		},
		Auth:             tasks.AuthConfig{TrustCallerAuthentication: true},
		FederationAccess: controller,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })
	project := ensureEnrollmentTestProject(
		t, service, "01HZNQ7VFPK1XGD8R5MABCD4EX", "example-project",
	)
	enrollment, err := service.CreateFederationEnrollment(ctx, tasks.FederationEnrollmentSpec{
		ProjectUID:       project.UID,
		SpokeInstanceUID: "01HZNQ7VFPK1XGD8R5MABCD4EA",
		Capabilities:     "claim",
		Actor:            "Example Operator",
	})
	require.NoError(t, err)
	issue := createFederationAccessIssue(t, service, project.ID)

	inspection, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, inspection.Close()) })
	_, err = inspection.ExecContext(ctx,
		`CREATE TABLE tasks.federation_fence_markers (attempt BIGINT NOT NULL)`)
	require.NoError(t, err)

	response := acquireFederationAccessClaim(t, service, project.ID, issue, enrollment.Token)
	assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())

	var markers, claims int
	require.NoError(t, inspection.QueryRowContext(ctx,
		`SELECT count(*) FROM tasks.federation_fence_markers`).Scan(&markers))
	require.NoError(t, inspection.QueryRowContext(ctx,
		`SELECT count(*) FROM tasks.issue_claims`).Scan(&claims))
	assert.Zero(t, markers)
	assert.Zero(t, claims)
}
