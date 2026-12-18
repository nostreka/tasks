package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A pre-metaproject daemon ignores the unknown ?metaproject= query parameter
// and answers with every issue in scope, which reads as "this group contains
// everything". The gate must refuse before the query is sent.
func TestListMetaprojectRejectsDaemonBeforeMetaprojectFilters(t *testing.T) {
	var listCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/health":
			_, _ = w.Write([]byte(`{"ok":true,"api_schema_version":"0.14.9"}`))
		case "/api/v1/projects/resolve":
			_, _ = w.Write([]byte(`{"project":{"id":1,"name":"example-project"}}`))
		case "/api/v1/issues", "/api/v1/projects/1/issues":
			listCalls.Add(1)
			_, _ = w.Write([]byte(`{"issues":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	_, _, err := executeRootCapture(t,
		contextWithBaseURL(context.Background(), server.URL),
		"--project", "example-project", "list", "--metaproject", "platform-cleanup")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires daemon API 0.15.0 or newer")
	assert.Contains(t, err.Error(), "reports 0.14.9")
	assert.Zero(t, listCalls.Load(), "the unfiltered endpoint must not be queried")
}

// Membership changes must leave as one request carrying every resolved UID:
// per-ref requests would let a multi-ref removal land halfway. A full ULID
// must also reach the daemon without a lookup, so `rm` still works when the
// issue is temporarily absent from the local federation projection.
func TestMetaprojectRmSendsOneAtomicPayloadAndPassesULIDThrough(t *testing.T) {
	const presentULID = "01HZY4S3N8QK7V2W9XBCDEFGHJ"
	const absentULID = "01HZY4S3N8QK7V2W9XBCDEFGZZ"

	var memberCalls atomic.Int32
	var gotBody atomic.Value
	var issueLookups atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/health":
			_, _ = w.Write([]byte(`{"ok":true,"api_schema_version":"0.15.0"}`))
		case r.URL.Path == "/api/v1/projects/resolve":
			_, _ = w.Write([]byte(`{"project":{"id":1,"name":"example-project"}}`))
		case r.URL.Path == "/api/v1/projects/1/issues/abc4":
			issueLookups.Add(1)
			_, _ = w.Write([]byte(`{"issue":{"uid":"` + presentULID + `","short_id":"abc4"}}`))
		case r.URL.Path == "/api/v1/metaprojects/platform-cleanup/members":
			memberCalls.Add(1)
			bs, _ := io.ReadAll(r.Body)
			gotBody.Store(bs)
			assert.Equal(t, http.MethodDelete, r.Method)
			_, _ = w.Write([]byte(`{"events":[],"changed":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	stdout, _, err := executeRootCapture(t,
		contextWithBaseURL(context.Background(), server.URL),
		"--project", "example-project", "metaprojects", "rm", "platform-cleanup",
		"abc4", absentULID)
	require.NoError(t, err)
	assert.Contains(t, stdout, "removed 2 issues from metaproject platform-cleanup")

	require.Equal(t, int32(1), memberCalls.Load(), "membership must change in a single request")
	assert.Equal(t, int32(1), issueLookups.Load(),
		"only the non-ULID ref needs a lookup; a full UID is passed through")

	var payload struct {
		IssueUIDs []string `json:"issue_uids"`
	}
	require.NoError(t, json.Unmarshal(gotBody.Load().([]byte), &payload))
	assert.Equal(t, []string{presentULID, absentULID}, payload.IssueUIDs)
}

// Catches: document/repository arrays becoming JSON strings when agents configure
// a metaproject through the CLI, leaving Seszat with no usable context shortcuts.
func TestMetaprojectMetadataAcceptsJSONArraysOnCreateAndEdit(t *testing.T) {
	var payloads []map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/health":
			_, _ = io.WriteString(w, `{"ok":true,"api_schema_version":"0.15.0"}`)
		case r.URL.Path == "/api/v1/projects/resolve":
			_, _ = io.WriteString(w, `{"project":{"id":1,"name":"example-project"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/metaprojects/topic":
			_, _ = io.WriteString(w, `{"metaproject":{"name":"topic","revision":1}}`)
		case r.Method == http.MethodPost || r.Method == http.MethodPatch:
			var body struct {
				Metadata map[string]json.RawMessage `json:"metadata"`
			}
			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
				return
			}
			payloads = append(payloads, body.Metadata)
			_, _ = io.WriteString(w, `{"metaproject":{"name":"topic","revision":2},"changed":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	for _, verb := range []string{"create", "edit"} {
		_, _, err := executeRootCapture(t, contextWithBaseURL(context.Background(), server.URL),
			"--project", "example-project", "metaprojects", verb, "topic",
			"--meta", `work.documents=["example-project/brief"]`, "--json-value")
		require.NoError(t, err)
	}
	require.Len(t, payloads, 2)
	for _, metadata := range payloads {
		assert.JSONEq(t, `["example-project/brief"]`, string(metadata["work.documents"]))
	}
}
