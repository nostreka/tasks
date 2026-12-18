package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nostreka/tasks/internal/api"
	"github.com/nostreka/tasks/internal/daemon"
	"github.com/nostreka/tasks/internal/db"
	"github.com/nostreka/tasks/internal/testenv"
)

// Catches: grouping through HTTP loses mutation events, duplicates overlapping
// tasks, or deletes a group using a revision from before its description was edited.
func TestMetaprojectHTTPPreservesTasksAndPublishesEvents(t *testing.T) {
	sink := &recordingSink{}
	env := testenv.New(t, func(cfg *daemon.ServerConfig) { cfg.Hooks = sink })
	firstProject := seedProject(t, env, "first-project")
	secondProject := seedProject(t, env, "second-project")
	first, _, err := env.DB.CreateIssue(t.Context(), db.CreateIssueParams{
		ProjectID: firstProject.ID, Title: "Shared task", Author: "user-a",
	})
	require.NoError(t, err)
	second, _, err := env.DB.CreateIssue(t.Context(), db.CreateIssueParams{
		ProjectID: secondProject.ID, Title: "Another task", Author: "user-a",
	})
	require.NoError(t, err)
	sub := env.Broadcaster.Subscribe(daemon.SubFilter{})
	defer sub.Unsub()
	var expectedEvents []int64
	var firstETag string
	for _, name := range []string{"alpha", "beta"} {
		resp, raw := envDoRaw(t, env, http.MethodPost, "/api/v1/metaprojects", map[string]any{
			"name": name, "actor": "user-a", "metadata": map[string]any{"docs": []string{"example-workspace/plan"}},
		}, nil)
		require.Equal(t, http.StatusCreated, resp.StatusCode, string(raw))
		var created api.MetaprojectMutationResponse
		require.NoError(t, json.Unmarshal(raw, &created.Body))
		require.NotNil(t, created.Body.Event)
		expectedEvents = append(expectedEvents, created.Body.Event.ID)
		if name == "alpha" {
			firstETag = resp.Header.Get("ETag")
		}
	}
	resp, raw := envDoRaw(t, env, http.MethodPatch, "/api/v1/metaprojects/alpha", map[string]any{
		"body": "Shared work across projects", "metadata": map[string]any{"repos": []string{"https://forge.example/team/repo"}}, "actor": "user-a",
	}, map[string]string{"If-Match": firstETag})
	require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
	var patched api.MetaprojectMutationResponse
	require.NoError(t, json.Unmarshal(raw, &patched.Body))
	require.NotNil(t, patched.Body.Event)
	expectedEvents = append(expectedEvents, patched.Body.Event.ID)
	for _, members := range []struct {
		group   string
		uids    []string
		changes int
	}{
		{"alpha", []string{first.UID, second.UID}, 2},
		{"beta", []string{first.UID}, 1},
		{"alpha", []string{first.UID}, 0}, // A retry must not publish a duplicate event.
	} {
		resp, raw := envDoRaw(t, env, http.MethodPost, "/api/v1/metaprojects/"+members.group+"/members",
			map[string]any{"issue_uids": members.uids, "actor": "user-a"}, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
		var out api.MetaprojectMembersResponse
		require.NoError(t, json.Unmarshal(raw, &out.Body))
		require.Len(t, out.Body.Events, members.changes)
		assert.Equal(t, members.changes > 0, out.Body.Changed)
		for _, event := range out.Body.Events {
			expectedEvents = append(expectedEvents, event.ID)
		}
	}
	resp, raw = envGetRaw(t, env, "/api/v1/issues?metaproject=alpha&metaproject=beta")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
	var listed api.ListAllIssuesResponse
	require.NoError(t, json.Unmarshal(raw, &listed.Body))
	require.Len(t, listed.Body.Issues, 2)
	assert.ElementsMatch(t, []string{first.UID, second.UID}, []string{listed.Body.Issues[0].UID, listed.Body.Issues[1].UID})
	for _, issue := range listed.Body.Issues {
		if issue.UID == first.UID {
			assert.Len(t, issue.Metaprojects, 2)
		}
	}
	resp, raw = envDoRaw(t, env, http.MethodDelete, "/api/v1/metaprojects/beta/members",
		map[string]any{"issue_uids": []string{first.UID}, "actor": "user-a"}, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
	var removed api.MetaprojectMembersResponse
	require.NoError(t, json.Unmarshal(raw, &removed.Body))
	require.Len(t, removed.Body.Events, 1)
	assert.Equal(t, db.EventMetaprojectMemberRemoved, removed.Body.Events[0].Type)
	expectedEvents = append(expectedEvents, removed.Body.Events[0].ID)
	resp, raw = envDoRaw(t, env, http.MethodDelete, "/api/v1/metaprojects/alpha?actor=user-a", nil,
		map[string]string{"If-Match": firstETag})
	require.Equal(t, http.StatusPreconditionFailed, resp.StatusCode, string(raw))
	resp, raw = envGetRaw(t, env, "/api/v1/metaprojects/alpha")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
	resp, raw = envDoRaw(t, env, http.MethodDelete, "/api/v1/metaprojects/alpha?actor=user-a", nil,
		map[string]string{"If-Match": resp.Header.Get("ETag")})
	require.Equal(t, http.StatusNoContent, resp.StatusCode, string(raw))
	for _, original := range []db.Issue{first, second} {
		current, err := env.DB.IssueByUID(t.Context(), original.UID, db.IncludeDeletedNo)
		require.NoError(t, err)
		assert.Equal(t, original, current)
	}
	// Deletion's retained event reaches both sinks even though its response has no body.
	events, err := env.DB.EventsAfter(t.Context(), db.EventsAfterParams{Limit: 100})
	require.NoError(t, err)
	for _, event := range events {
		if event.Type == "metaproject.deleted" {
			expectedEvents = append(expectedEvents, event.ID)
		}
	}
	assert.Equal(t, expectedEvents, drainBroadcastIDs(t, sub.Ch, 20*time.Millisecond))
	var hookIDs []int64
	for _, event := range sink.snapshot() {
		hookIDs = append(hookIDs, event.ID)
	}
	assert.Equal(t, expectedEvents, hookIDs)
}

type projectOnlyMetaprojectAccess struct{}

func (projectOnlyMetaprojectAccess) Authorize(_ context.Context, request daemon.HostAccessRequest) (daemon.HostAccessDecision, error) {
	if request.Operation.AllProjects {
		return daemon.HostAccessDecision{}, daemon.ErrHostAccessDenied
	}
	return daemon.HostAccessDecision{}, nil
}

// Catches: adding global group summaries or filters exposes group identities
// through an existing issue read authorized for only one project.
func TestMetaprojectReadsRespectHostProjectScope(t *testing.T) {
	dbh := openTestDB(t)
	project, err := dbh.db.CreateProject(t.Context(), "example-project")
	require.NoError(t, err)
	issue, _, err := dbh.db.CreateIssue(t.Context(), db.CreateIssueParams{
		ProjectID: project.ID, Title: "Example task", Author: "user-a",
	})
	require.NoError(t, err)
	group, _, err := dbh.db.CreateMetaproject(t.Context(), db.CreateMetaprojectIn{Name: "private-topic", Actor: "user-a"})
	require.NoError(t, err)
	_, err = dbh.db.AddMetaprojectMembers(t.Context(), db.MetaprojectMembersIn{Ref: group.UID, IssueUIDs: []string{issue.UID}, Actor: "user-a"})
	require.NoError(t, err)
	server := daemon.NewServer(daemon.ServerConfig{DB: dbh.db, HostAccess: projectOnlyMetaprojectAccess{}})
	t.Cleanup(func() { _ = server.Close() })
	for _, tc := range []struct {
		path string
		want int
	}{
		{fmt.Sprintf("/api/v1/projects/%d/issues", project.ID), http.StatusOK},
		{fmt.Sprintf("/api/v1/issues?project_id=%d", project.ID), http.StatusOK},
		{"/api/v1/metaprojects", http.StatusNotFound},
		{"/api/v1/metaprojects/" + group.UID, http.StatusNotFound},
		{fmt.Sprintf("/api/v1/projects/%d/issues?metaproject=%s", project.ID, group.UID), http.StatusNotFound},
		{fmt.Sprintf("/api/v1/projects/%d/issues?metaproject=unknown", project.ID), http.StatusNotFound},
	} {
		request := httptest.NewRequest(http.MethodGet, tc.path, nil)
		ctx := daemon.WithPrincipal(request.Context(), daemon.Principal{Kind: daemon.PrincipalHost, Subject: "example-host", Actor: "user-a"})
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request.WithContext(ctx))
		require.Equal(t, tc.want, response.Code, tc.path+": "+response.Body.String())
		assert.NotContains(t, response.Body.String(), group.UID)
		assert.NotContains(t, response.Body.String(), group.Name)
	}
}
