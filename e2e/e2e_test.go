package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nostreka/tasks/internal/testenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gitcmd "go.kenn.io/kit/git/cmd"
)

func TestSmoke_FullLifecycle(t *testing.T) {
	env := testenv.New(t)
	dir := initRepo(t, "https://github.com/wesm/system.git")

	// 1. init via HTTP.
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects",
		map[string]any{"start_path": dir, "actor": "user-a"}))

	// 2. resolve project id.
	pid := resolvePID(t, env.HTTP, env.URL, dir)
	pidStr := strconv.FormatInt(pid, 10)

	// 3. create issue. Capture short_id from the response so subsequent
	// calls address the issue by its short_id (the {ref} URL component
	// rejects bare numeric ids).
	first := createIssue(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues",
		map[string]any{"actor": "agent", "title": "first", "body": "details"})

	// 4. list — body must contain the issue title.
	listBody := getBody(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues")
	assert.Contains(t, listBody, `"title":"first"`)

	// 5. comment.
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues/"+first.ShortID+"/comments",
		map[string]any{"actor": "agent", "body": "looks good"}))

	// 6. close — and verify the issue is actually closed before we move on.
	// A 200 from the action endpoint is necessary but not sufficient; a buggy
	// handler could no-op while still answering 200.
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues/"+first.ShortID+"/actions/close",
		map[string]any{
			"actor":    "agent",
			"reason":   "done",
			"message":  "Closed after verifying the fix end to end across the affected code paths.",
			"evidence": []map[string]any{{"type": "commit", "sha": "abc1234"}},
		}))
	closedBody := getBody(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues/"+first.ShortID)
	assert.Contains(t, closedBody, `"status":"closed"`, "issue must be closed before reopen")

	// 7. reopen.
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues/"+first.ShortID+"/actions/reopen",
		map[string]any{"actor": "agent"}))

	// 8. show with comments — issue is open again, comment from step 5 is preserved.
	showBody := getBody(t, env.HTTP, env.URL+"/api/v1/projects/"+pidStr+"/issues/"+first.ShortID)
	assert.Contains(t, showBody, `"body":"looks good"`)
	assert.Contains(t, showBody, `"status":"open"`)
}

// helpers

func initRepo(t *testing.T, origin string) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "--quiet")
	runGit(t, dir, "remote", "add", "origin", origin)
	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	stdout, stderr, err := gitcmd.New().Run(t.Context(), dir, nil, args...)
	require.NoErrorf(t, err, "git %v: %s%s", args, stdout, stderr)
}

// postJSON sends a request through the bounded testenv client so a hung
// handler fails the test fast instead of stalling on the global timeout.
func postJSON(t *testing.T, client *http.Client, url string, body any) *http.Response {
	t.Helper()
	bs, err := json.Marshal(body)
	require.NoError(t, err)
	deadline := time.Now().Add(5 * time.Second)
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, bytes.NewReader(bs))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req) //nolint:gosec // G704: test-only loopback, caller-controlled URL
		require.NoError(t, err)
		if resp.StatusCode != http.StatusInternalServerError {
			return resp
		}
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, err)
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		if !isSQLiteBusyMessage(string(raw)) || time.Now().After(deadline) {
			return resp
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
}

func isSQLiteBusyMessage(msg string) bool {
	msg = strings.ToLower(msg)
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "sqlite_busy")
}

// getBody runs a GET via the bounded testenv client and returns the response
// body as a string. The body is fully drained so the connection can be reused.
func getBody(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	require.NoError(t, err)
	resp, err := client.Do(req) //nolint:gosec // G704: test-only loopback, caller-controlled URL
	require.NoError(t, err)
	body := drain(t, resp)
	require.Equal(t, 200, resp.StatusCode, body)
	return body
}

func requireOK(t *testing.T, resp *http.Response) {
	t.Helper()
	body := drain(t, resp)
	require.Equalf(t, 200, resp.StatusCode, "body: %s", body)
}

// createdIssue is the minimal view of an issue returned from a POST
// /issues create call. ShortID is what subsequent {ref} URL components
// must use (numeric ids no longer resolve).
type createdIssue struct {
	ShortID string
	UID     string
}

// createIssue posts a create-issue body and returns the new issue's
// short_id and uid, asserting a 200.
func createIssue(t *testing.T, client *http.Client, url string, body any) createdIssue {
	t.Helper()
	resp := postJSON(t, client, url, body)
	bs := drain(t, resp)
	require.Equalf(t, 200, resp.StatusCode, "create issue body: %s", bs)
	return decodeMutationIssue(t, []byte(bs))
}

// decodeMutationIssue extracts the (short_id, uid) pair from a
// MutationResponse-shaped body.
func decodeMutationIssue(t *testing.T, body []byte) createdIssue {
	t.Helper()
	var parsed struct {
		Issue struct {
			ShortID string `json:"short_id"`
			UID     string `json:"uid"`
		} `json:"issue"`
	}
	require.NoErrorf(t, json.Unmarshal(body, &parsed), "decode mutation body: %s", body)
	require.NotEmptyf(t, parsed.Issue.ShortID, "short_id missing from response: %s", body)
	return createdIssue{ShortID: parsed.Issue.ShortID, UID: parsed.Issue.UID}
}

func resolvePID(t *testing.T, client *http.Client, baseURL, dir string) int64 {
	t.Helper()
	resp := postJSON(t, client, baseURL+"/api/v1/projects/resolve", map[string]any{"start_path": dir})
	body := drain(t, resp)
	require.Equal(t, 200, resp.StatusCode, body)
	var b struct {
		Project struct{ ID int64 } `json:"project"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &b), body)
	return b.Project.ID
}

// drain reads and closes the response body, returning the contents as a
// string. Use this on every response so the http.Client's connection pool can
// be reused.
func drain(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	bs, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(bs)
}

// TestSmoke_Plan4Events exercises Plan 4 end-to-end via HTTP:
//  1. boot daemon, init two projects A/B, create one issue each
//  2. capture baseline cursor for project A so setup events are absorbed
//  3. open SSE consumer for project A with cursor = baseline_A
//  4. mutate project A (comment, label, assign), and project B (comment)
//  5. SSE consumer sees three frames (A's events) and no project B events
//  6. polling client returns three events from baseline_A; subsequent poll empty
//  7. parent --replace path emits issue.unlinked + issue.linked + issue.created
//  8. purge issue 1 in project A → SSE sees sync.reset_required, stream closes
//  9. polling client (with stale cursor) gets reset_required:true
//  10. reconnect SSE with reset cursor; resume cleanly with no further events
func TestSmoke_Plan4Events(t *testing.T) {
	env := testenv.New(t)
	dirA := initRepo(t, "https://github.com/wesm/plan4-a.git")
	dirB := initRepo(t, "https://github.com/wesm/plan4-b.git")

	// 1. init both projects.
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects",
		map[string]any{"start_path": dirA, "actor": "user-a"}))
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects",
		map[string]any{"start_path": dirB, "actor": "user-a"}))

	pidA := resolvePID(t, env.HTTP, env.URL, dirA)
	pidB := resolvePID(t, env.HTTP, env.URL, dirB)
	pidAStr := strconv.FormatInt(pidA, 10)
	pidBStr := strconv.FormatInt(pidB, 10)

	// One issue in each.
	firstA := createIssue(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues",
		map[string]any{"actor": "agent", "title": "first-A"})
	firstB := createIssue(t, env.HTTP, env.URL+"/api/v1/projects/"+pidBStr+"/issues",
		map[string]any{"actor": "agent", "title": "first-B"})

	// 2. baseline cursor for project A.
	baselineA := pollNextAfterID(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/events?after_id=0")
	require.Greater(t, baselineA, int64(0))

	// 3. open SSE consumer at baseline_A.
	sseResp := openSSEAt(t, env.HTTP, env.URL+"/api/v1/events/stream?project_id="+pidAStr+
		"&after_id="+strconv.FormatInt(baselineA, 10))
	defer func() { _ = sseResp.Body.Close() }()
	framer := newSmokeFramer(sseResp.Body)

	// 4. mutate.
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues/"+firstA.ShortID+"/comments",
		map[string]any{"actor": "agent", "body": "comment-1"}))
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues/"+firstA.ShortID+"/labels",
		map[string]any{"actor": "agent", "label": "bug"}))
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues/"+firstA.ShortID+"/actions/assign",
		map[string]any{"actor": "agent", "owner": "claude"}))
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidBStr+"/issues/"+firstB.ShortID+"/comments",
		map[string]any{"actor": "agent", "body": "comment-B"}))

	// 5. SSE sees exactly the three project-A frames.
	frames := framer.NextN(t, 3, 2*time.Second)
	require.Len(t, frames, 3)
	assert.Equal(t, "issue.commented", frames[0].event)
	assert.Equal(t, "issue.labeled", frames[1].event)
	assert.Equal(t, "issue.assigned", frames[2].event)

	// 6. polling client returns the same three; subsequent poll is empty.
	resp, err := env.HTTP.Get(env.URL + "/api/v1/projects/" + pidAStr +
		"/events?after_id=" + strconv.FormatInt(baselineA, 10))
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var pollBody struct {
		ResetRequired bool `json:"reset_required"`
		Events        []struct {
			Type string `json:"type"`
		} `json:"events"`
		NextAfterID int64 `json:"next_after_id"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&pollBody))
	require.Len(t, pollBody.Events, 3)
	require.Greater(t, pollBody.NextAfterID, baselineA)

	resp2, err := env.HTTP.Get(env.URL + "/api/v1/projects/" + pidAStr +
		"/events?after_id=" + strconv.FormatInt(pollBody.NextAfterID, 10))
	require.NoError(t, err)
	defer func() { _ = resp2.Body.Close() }()
	var poll2 struct {
		Events      []struct{} `json:"events"`
		NextAfterID int64      `json:"next_after_id"`
	}
	require.NoError(t, json.NewDecoder(resp2.Body).Decode(&poll2))
	assert.Len(t, poll2.Events, 0)
	assert.Equal(t, pollBody.NextAfterID, poll2.NextAfterID)

	// 7. parent --replace: create a child with parent firstA, then re-link to a fresh new-parent with replace.
	childA := createIssue(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues",
		map[string]any{"actor": "agent", "title": "child",
			"links": []map[string]any{{"type": "parent", "to_ref": firstA.ShortID}}})
	newParentA := createIssue(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues",
		map[string]any{"actor": "agent", "title": "new-parent"})
	requireOK(t, postJSON(t, env.HTTP, env.URL+"/api/v1/projects/"+pidAStr+"/issues/"+childA.ShortID+"/links",
		map[string]any{"actor": "agent", "type": "parent", "to_ref": newParentA.ShortID, "replace": true}))

	// New SSE frames: issue.created (childA), issue.created (newParentA),
	// then issue.unlinked + issue.linked from the replace.
	moreFrames := framer.NextN(t, 4, 2*time.Second)
	require.Len(t, moreFrames, 4)
	assert.Equal(t, "issue.created", moreFrames[0].event)
	assert.Equal(t, "issue.created", moreFrames[1].event)
	assert.Equal(t, "issue.unlinked", moreFrames[2].event, "replace must emit unlinked first")
	assert.Equal(t, "issue.linked", moreFrames[3].event, "then linked")

	// 8. purge firstA (issue 1 in project A).
	purgeURL := env.URL + "/api/v1/projects/" + pidAStr + "/issues/" + firstA.ShortID + "/actions/purge"
	pReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, purgeURL,
		strings.NewReader(`{"actor":"agent"}`))
	require.NoError(t, err)
	pReq.Header.Set("Content-Type", "application/json")
	pReq.Header.Set("X-Kata-Confirm", "PURGE plan4-a#"+firstA.ShortID)
	pResp, err := env.HTTP.Do(pReq) //nolint:gosec // G704: test-only loopback
	require.NoError(t, err)
	_ = pResp.Body.Close()
	require.Equal(t, 200, pResp.StatusCode)

	resetFrames := framer.NextN(t, 1, 2*time.Second)
	require.Len(t, resetFrames, 1)
	assert.Equal(t, "sync.reset_required", resetFrames[0].event)
	resetID, err := strconv.ParseInt(resetFrames[0].id, 10, 64)
	require.NoError(t, err)
	require.Greater(t, resetID, int64(0))

	// 9. polling client with stale cursor.
	resp3, err := env.HTTP.Get(env.URL + "/api/v1/projects/" + pidAStr +
		"/events?after_id=" + strconv.FormatInt(baselineA, 10))
	require.NoError(t, err)
	defer func() { _ = resp3.Body.Close() }()
	var poll3 struct {
		ResetRequired bool  `json:"reset_required"`
		ResetAfterID  int64 `json:"reset_after_id"`
		NextAfterID   int64 `json:"next_after_id"`
	}
	require.NoError(t, json.NewDecoder(resp3.Body).Decode(&poll3))
	assert.True(t, poll3.ResetRequired)
	assert.Equal(t, resetID, poll3.ResetAfterID)
	assert.Equal(t, resetID, poll3.NextAfterID)

	// 10. reconnect SSE with reset cursor; should be clean (no further frames).
	sseResp2 := openSSEAt(t, env.HTTP, env.URL+"/api/v1/events/stream?project_id="+pidAStr+
		"&after_id="+strconv.FormatInt(resetID, 10))
	defer func() { _ = sseResp2.Body.Close() }()
	framer2 := newSmokeFramer(sseResp2.Body)
	noMore := framer2.NextN(t, 1, 200*time.Millisecond)
	assert.Len(t, noMore, 0, "no further frames after reset cursor")
}

// pollNextAfterID issues a GET poll and returns next_after_id.
func pollNextAfterID(t *testing.T, client *http.Client, url string) int64 {
	t.Helper()
	resp, err := client.Get(url) //nolint:gosec // G107: test-only loopback
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, 200, resp.StatusCode)
	var b struct {
		NextAfterID int64 `json:"next_after_id"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&b))
	return b.NextAfterID
}

// openSSEAt opens an SSE GET with Accept: text/event-stream. The body is
// returned with the connection's full byte stream intact — smokeFramer's
// per-line scanner skips comment lines (": connected\n\n", heartbeats), so
// callers can wrap with newSmokeFramer without a fixed-byte preamble skip
// (which used to over- or under-consume bytes when frames raced the comment).
func openSSEAt(t *testing.T, client *http.Client, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	require.NoError(t, err)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req) //nolint:gosec // G107: test-only loopback
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode)
	return resp
}

type smokeSSEFrame struct {
	id    string
	event string
	data  string
}

// smokeFramer streams SSE frames so callers can pull them one at a time
// across multiple test phases without re-creating the bufio.Reader each call
// (which would race with any in-flight ReadString or drop bytes the previous
// reader had buffered).
type smokeFramer struct {
	framesCh chan smokeSSEFrame
}

func newSmokeFramer(body io.Reader) *smokeFramer {
	f := &smokeFramer{framesCh: make(chan smokeSSEFrame, 16)}
	go func() {
		defer close(f.framesCh)
		rd := bufio.NewReader(body)
		cur := smokeSSEFrame{}
		for {
			s, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			line := strings.TrimRight(s, "\r\n")
			switch {
			case line == "":
				if cur.id != "" || cur.event != "" || cur.data != "" {
					f.framesCh <- cur
					cur = smokeSSEFrame{}
				}
			case strings.HasPrefix(line, ":"):
				// heartbeat / comment — ignore
			case strings.HasPrefix(line, "id: "):
				cur.id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "event: "):
				cur.event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				cur.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	return f
}

func (f *smokeFramer) Next(t *testing.T, timeout time.Duration) (smokeSSEFrame, bool) {
	t.Helper()
	select {
	case fr, ok := <-f.framesCh:
		return fr, ok
	case <-time.After(timeout):
		return smokeSSEFrame{}, false
	}
}

func (f *smokeFramer) NextN(t *testing.T, n int, timeout time.Duration) []smokeSSEFrame {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var frames []smokeSSEFrame
	for len(frames) < n {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return frames
		}
		fr, ok := f.Next(t, remaining)
		if !ok {
			return frames
		}
		frames = append(frames, fr)
	}
	return frames
}
