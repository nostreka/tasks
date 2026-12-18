package mcpserver

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/nostreka/tasks/internal/daemon"
	"github.com/nostreka/tasks/internal/db"
	"github.com/nostreka/tasks/internal/db/sqlitestore"
	kataclient "github.com/nostreka/tasks/pkg/client"
	"github.com/nostreka/tasks/pkg/client/generated"
)

func TestAdministrationToolsArePublished(t *testing.T) {
	session := connectTestServerWithOptions(t, Options{
		Client: &kataclient.Client{}, Scope: NewAllScope(), EnableTokenAdmin: true,
		Actor: "example-agent", Version: "test-version",
	})
	result, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	names := map[string]bool{}
	for _, tool := range result.Tools {
		names[tool.Name] = true
	}
	require.False(t, names["tasks.federation_enroll"], "credential-minting enrollment must stay outside MCP")
	for _, name := range []string{
		"tasks.digest", "tasks.events", "tasks.import_issues",
		"tasks.federation_enrollment_revoke",
		"tasks.federation_leave", "tasks.federation_quarantine", "tasks.federation_rebind", "tasks.federation_status",
		"tasks.project_create", "tasks.project_merge", "tasks.project_purge", "tasks.project_remove",
		"tasks.project_restore", "tasks.project_update", "tasks.projects", "tasks.system",
		"tasks.recurrence_delete", "tasks.recurrence_update", "tasks.recurrences",
		"tasks.sync_once", "tasks.sync_status", "tasks.sync_update",
		"tasks.token_create", "tasks.token_revoke", "tasks.tokens",
	} {
		require.True(t, names[name], name)
	}
}

func TestAdministrationToolsRoundTripAgainstDaemon(t *testing.T) {
	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	_, err = store.CreateProject(t.Context(), "initial-project")
	require.NoError(t, err)
	daemonServer := daemon.NewServer(daemon.ServerConfig{DB: store, StartedAt: time.Now().UTC()})
	t.Cleanup(func() { require.NoError(t, daemonServer.Close()) })
	httpServer := httptest.NewServer(daemonServer.Handler())
	t.Cleanup(httpServer.Close)
	client, err := kataclient.NewWithHTTPClient(httpServer.URL, httpServer.Client())
	require.NoError(t, err)
	session := connectTestServerWithOptions(t, Options{Client: client, Scope: NewAllScope(), EnableTokenAdmin: true, Actor: "example-agent", Version: "test-version"})

	created := callAdministrationTool(t, session, "tasks.project_create", map[string]any{"name": "created-project"})
	require.Equal(t, "created-project", created["project"].(map[string]any)["name"])
	updated := callAdministrationTool(t, session, "tasks.project_update", map[string]any{"project": "created-project", "action": "rename", "name": "renamed-project"})
	require.Equal(t, "renamed-project", updated["project"].(map[string]any)["name"])

	recurrence := callAdministrationTool(t, session, "tasks.recurrence_update", map[string]any{
		"project": "renamed-project", "action": "create", "dtstart": "2026-09-01", "rrule": "FREQ=WEEKLY", "timezone": "UTC",
		"template": map[string]any{"title": "Weekly review", "owner": "example-agent"},
	})["recurrence"].(map[string]any)
	uid := recurrence["uid"].(string)
	require.Equal(t, "example-agent", recurrence["template_owner"])
	cleared := callAdministrationTool(t, session, "tasks.recurrence_update", map[string]any{
		"project": "renamed-project", "action": "patch", "uid": uid, "revision": recurrence["revision"],
		"template_patch": map[string]any{"clear_owner": true},
	})["recurrence"].(map[string]any)
	require.NotContains(t, cleared, "template_owner", "template_patch clear_owner must reach the daemon")
	listed := callAdministrationTool(t, session, "tasks.recurrences", map[string]any{"project": "renamed-project"})
	require.Len(t, listed["recurrences"], 1)
	callAdministrationTool(t, session, "tasks.recurrence_delete", map[string]any{"project": "renamed-project", "uid": uid, "revision": cleared["revision"]})

	now := time.Now().UTC().Format(time.RFC3339)
	imported := callAdministrationTool(t, session, "tasks.import_issues", map[string]any{
		"project": "renamed-project", "source": "example-source", "items": []any{map[string]any{
			"external_id": "example-1", "title": "Imported task", "author": "example-agent", "status": "open", "created_at": now, "updated_at": now,
		}},
	})
	require.EqualValues(t, 1, imported["result"].(map[string]any)["created"])

	digest := callAdministrationTool(t, session, "tasks.digest", map[string]any{"project": "renamed-project", "since": time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)})
	require.NotEmpty(t, digest["digests"])
	events := callAdministrationTool(t, session, "tasks.events", map[string]any{"project": "renamed-project", "mode": "poll", "after": 0, "limit": 100})
	require.NotEmpty(t, events["events"])
	system := callAdministrationTool(t, session, "tasks.system", map[string]any{})
	require.NotEmpty(t, system["instance_uid"])
	require.NotContains(t, system, "db_path")
	// Enrollment credentials are minted through the CLI/daemon, never MCP.
	renamed, err := store.ProjectByName(t.Context(), "renamed-project")
	require.NoError(t, err)
	actor := "example-agent"
	_, err = client.EnableProjectFederation(t.Context(), &generated.EnableProjectFederationRequestOptions{
		PathParams: &generated.EnableProjectFederationPath{ProjectID: renamed.ID},
		Body:       &generated.EnableProjectFederationBody{Actor: &actor},
	})
	require.NoError(t, err)
	enrolled, err := client.CreateFederationEnrollment(t.Context(), &generated.CreateFederationEnrollmentRequestOptions{Body: &generated.CreateFederationEnrollmentBody{
		Actor: &actor, ProjectID: renamed.ID,
		SpokeInstanceUID: system["instance_uid"].(string), Capabilities: "pull",
	}})
	require.NoError(t, err)
	enrollmentID := enrolled.ID
	federation := callAdministrationTool(t, session, "tasks.federation_status", map[string]any{})
	require.NotEmpty(t, federation["enrollments"])
	require.NotContains(t, federation["enrollments"].([]any)[0].(map[string]any), "token")
	callAdministrationTool(t, session, "tasks.federation_enrollment_revoke", map[string]any{"id": enrollmentID})
	token := callAdministrationTool(t, session, "tasks.token_create", map[string]any{"token_actor": "automation-agent", "name": "automation"})
	require.NotEmpty(t, token["token"])
	tokenID := token["record"].(map[string]any)["id"]
	tokens := callAdministrationTool(t, session, "tasks.tokens", map[string]any{})
	require.NotEmpty(t, tokens["tokens"])
	require.NotContains(t, tokens["tokens"].([]any)[0].(map[string]any), "token")
	callAdministrationTool(t, session, "tasks.token_revoke", map[string]any{"id": tokenID})
	callAdministrationTool(t, session, "tasks.project_create", map[string]any{"name": "lifecycle-project"})
	callAdministrationTool(t, session, "tasks.project_remove", map[string]any{"project": "lifecycle-project"})
	callAdministrationTool(t, session, "tasks.project_restore", map[string]any{"project": "lifecycle-project"})
	callAdministrationTool(t, session, "tasks.project_remove", map[string]any{"project": "lifecycle-project"})
	purged := callAdministrationTool(t, session, "tasks.project_purge", map[string]any{"project": "lifecycle-project", "confirm": "PURGE lifecycle-project"})
	require.Equal(t, true, purged["purged"])
}

func TestProjectUpdateActionsReturnCompleteProjectSummary(t *testing.T) {
	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	project, err := store.CreateProject(t.Context(), "example-project")
	require.NoError(t, err)
	alias, err := store.AttachAlias(t.Context(), project.ID, "host-a.example/repository", "git")
	require.NoError(t, err)

	daemonServer := daemon.NewServer(daemon.ServerConfig{DB: store, StartedAt: time.Now().UTC()})
	t.Cleanup(func() { require.NoError(t, daemonServer.Close()) })
	httpServer := httptest.NewServer(daemonServer.Handler())
	t.Cleanup(httpServer.Close)
	client, err := kataclient.NewWithHTTPClient(httpServer.URL, httpServer.Client())
	require.NoError(t, err)
	session := connectTestServerWithOptions(t, Options{
		Client: client, Scope: NewAllScope(), Actor: "example-agent", Version: "test-version",
	})

	requireCompleteProject := func(output map[string]any) {
		t.Helper()
		summary := output["project"].(map[string]any)
		require.EqualValues(t, project.ID, summary["id"])
		require.Equal(t, project.UID, summary["uid"])
		require.Equal(t, project.Name, summary["name"])
		require.EqualValues(t, project.Revision, summary["revision"])
		require.Equal(t, formatTime(project.CreatedAt), summary["created_at"])
		require.Equal(t, false, summary["archived"])
	}

	rewritten := callAdministrationTool(t, session, "tasks.project_update", map[string]any{
		"project": project.Name, "action": "rewrite_author", "from": "user-a", "to": "user-b",
	})
	requireCompleteProject(rewritten)

	detached := callAdministrationTool(t, session, "tasks.project_update", map[string]any{
		"project": project.Name, "action": "detach_alias", "alias_id": alias.ID, "force": true,
	})
	requireCompleteProject(detached)
}

func TestProjectUpdateDetachAliasReturnsArchivedProjectSummary(t *testing.T) {
	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "tasks.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	project, err := store.CreateProject(t.Context(), "archived-project")
	require.NoError(t, err)
	archived, _, err := store.RemoveProject(t.Context(), db.RemoveProjectParams{
		ProjectID: project.ID, Actor: "example-agent",
	})
	require.NoError(t, err)
	alias, err := store.AttachAlias(t.Context(), project.ID, "host-a.example/archived-repository", "git")
	require.NoError(t, err)

	daemonServer := daemon.NewServer(daemon.ServerConfig{DB: store, StartedAt: time.Now().UTC()})
	t.Cleanup(func() { require.NoError(t, daemonServer.Close()) })
	httpServer := httptest.NewServer(daemonServer.Handler())
	t.Cleanup(httpServer.Close)
	client, err := kataclient.NewWithHTTPClient(httpServer.URL, httpServer.Client())
	require.NoError(t, err)
	session := connectTestServerWithOptions(t, Options{
		Client: client, Scope: NewAllScope(), Actor: "example-agent", Version: "test-version",
	})

	detached := callAdministrationTool(t, session, "tasks.project_update", map[string]any{
		"project": archived.Name, "action": "detach_alias", "alias_id": alias.ID, "force": true,
	})
	summary := detached["project"].(map[string]any)
	require.EqualValues(t, archived.ID, summary["id"])
	require.Equal(t, archived.UID, summary["uid"])
	require.Equal(t, archived.Name, summary["name"])
	require.EqualValues(t, archived.Revision, summary["revision"])
	require.Equal(t, formatTime(archived.CreatedAt), summary["created_at"])
	require.Equal(t, true, summary["archived"])
	require.Equal(t, formatTime(*archived.DeletedAt), summary["deleted_at"])
}

func TestProjectUpdateDoesNotReadProjectAfterMutationCommit(t *testing.T) {
	for _, action := range []string{"rewrite_author", "detach_alias"} {
		t.Run(action, func(t *testing.T) {
			store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "tasks.db"))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			project, err := store.CreateProject(t.Context(), "example-project")
			require.NoError(t, err)
			issue, _, err := store.CreateIssue(t.Context(), db.CreateIssueParams{
				ProjectID: project.ID, Title: "Example issue", Author: "user-a",
			})
			require.NoError(t, err)
			alias, err := store.AttachAlias(t.Context(), project.ID, "host-a.example/repository", "git")
			require.NoError(t, err)

			daemonServer := daemon.NewServer(daemon.ServerConfig{DB: store, StartedAt: time.Now().UTC()})
			t.Cleanup(func() { require.NoError(t, daemonServer.Close()) })
			var mutationCommitted atomic.Bool
			var postMutationReads atomic.Int32
			daemonHandler := daemonServer.Handler()
			httpServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if mutationCommitted.Load() && request.Method == http.MethodGet && request.URL.Path == "/api/v1/projects" {
					postMutationReads.Add(1)
					http.Error(writer, "project catalog unavailable", http.StatusInternalServerError)
					return
				}
				daemonHandler.ServeHTTP(writer, request)
				if request.Method == http.MethodPost || request.Method == http.MethodDelete {
					mutationCommitted.Store(true)
				}
			}))
			t.Cleanup(httpServer.Close)
			client, err := kataclient.NewWithHTTPClient(httpServer.URL, httpServer.Client())
			require.NoError(t, err)
			session := connectTestServerWithOptions(t, Options{
				Client: client, Scope: NewAllScope(), Actor: "example-agent", Version: "test-version",
			})

			arguments := map[string]any{"project": project.Name, "action": action}
			if action == "rewrite_author" {
				arguments["from"] = "user-a"
				arguments["to"] = "user-b"
			} else {
				arguments["alias_id"] = alias.ID
				arguments["force"] = true
			}
			output := callAdministrationTool(t, session, "tasks.project_update", arguments)
			require.True(t, mutationCommitted.Load())
			require.Zero(t, postMutationReads.Load())
			summary := output["project"].(map[string]any)
			require.EqualValues(t, project.ID, summary["id"])
			require.Equal(t, project.UID, summary["uid"])
			require.EqualValues(t, project.Revision, summary["revision"])
			require.Equal(t, formatTime(project.CreatedAt), summary["created_at"])
			if action == "rewrite_author" {
				require.Equal(t, true, output["changed"])
				updated, showErr := store.IssueByID(t.Context(), issue.ID)
				require.NoError(t, showErr)
				require.Equal(t, "user-b", updated.Author)
			} else {
				_, aliasErr := store.AliasByID(t.Context(), alias.ID)
				require.ErrorIs(t, aliasErr, db.ErrNotFound)
			}
		})
	}
}

func callAdministrationTool(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) map[string]any {
	t.Helper()
	result, err := session.CallTool(t.Context(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	require.NoError(t, err)
	require.False(t, result.IsError, "%s: %s", name, mustJSON(t, result))
	return result.StructuredContent.(map[string]any)
}
