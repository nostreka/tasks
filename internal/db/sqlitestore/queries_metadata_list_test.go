package sqlitestore_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nostreka/tasks/internal/db"
	"github.com/nostreka/tasks/internal/db/sqlitestore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeIssueWithMetadata creates an issue with the given metadata blob.
func makeIssueWithMetadata(t *testing.T, d *sqlitestore.Store, projectID int64, title string, meta map[string]json.RawMessage) db.Issue {
	t.Helper()
	issue, _, err := d.CreateIssue(context.Background(), db.CreateIssueParams{
		ProjectID: projectID,
		Title:     title,
		Author:    "tester",
		Metadata:  meta,
	})
	require.NoError(t, err)
	return issue
}

// TestListIssues_MetaPresenceFilter pins that `key` alone matches any issue
// where that flat key is present in top-level metadata.
func TestListIssues_MetaPresenceFilter(t *testing.T) {
	d, ctx, p := setupTestProject(t)
	with := makeIssueWithMetadata(t, d, p.ID, "has key", map[string]json.RawMessage{
		"work.attention": json.RawMessage(`"needs-human"`),
	})
	_ = makeIssueWithMetadata(t, d, p.ID, "no key", map[string]json.RawMessage{
		"other": json.RawMessage(`"v"`),
	})

	got, err := d.ListIssues(ctx, db.ListIssuesParams{
		ProjectID: p.ID,
		Meta:      []db.MetaFilter{{Key: "work.attention"}},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, with.ShortID, got[0].ShortID)
}

// TestListIssues_MetaEqualityFilter pins that `key=value` matches only issues
// whose string-valued key equals value.
func TestListIssues_MetaEqualityFilter(t *testing.T) {
	d, ctx, p := setupTestProject(t)
	stuck := makeIssueWithMetadata(t, d, p.ID, "stuck", map[string]json.RawMessage{
		"work.attention": json.RawMessage(`"stuck"`),
	})
	_ = makeIssueWithMetadata(t, d, p.ID, "ok", map[string]json.RawMessage{
		"work.attention": json.RawMessage(`"ok"`),
	})

	got, err := d.ListIssues(ctx, db.ListIssuesParams{
		ProjectID: p.ID,
		Meta:      []db.MetaFilter{{Key: "work.attention", Value: "stuck", HasValue: true}},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, stuck.ShortID, got[0].ShortID)
}

// TestListIssues_MetaFlatDottedKeyDoesNotTraverseNested is the adversarial
// case: a flat dotted key `work.branch` must NOT match a nested object
// {"work":{"branch":...}}. json_each iterates only top-level keys, so the
// nested issue exposes key "work" (an object), never "work.branch".
func TestListIssues_MetaFlatDottedKeyDoesNotTraverseNested(t *testing.T) {
	d, ctx, p := setupTestProject(t)
	flat := makeIssueWithMetadata(t, d, p.ID, "flat", map[string]json.RawMessage{
		"work.branch": json.RawMessage(`"feature/x"`),
	})
	_ = makeIssueWithMetadata(t, d, p.ID, "nested", map[string]json.RawMessage{
		"work": json.RawMessage(`{"branch":"feature/x"}`),
	})

	// Presence filter: only the flat issue has the top-level "work.branch" key.
	got, err := d.ListIssues(ctx, db.ListIssuesParams{
		ProjectID: p.ID,
		Meta:      []db.MetaFilter{{Key: "work.branch"}},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, flat.ShortID, got[0].ShortID)

	// Equality filter: same — nested must not match.
	got, err = d.ListIssues(ctx, db.ListIssuesParams{
		ProjectID: p.ID,
		Meta:      []db.MetaFilter{{Key: "work.branch", Value: "feature/x", HasValue: true}},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, flat.ShortID, got[0].ShortID)
}

// TestListIssues_MetaFiltersAndTogether pins that multiple meta filters AND,
// and combine with status/label filters.
func TestListIssues_MetaFiltersAndTogether(t *testing.T) {
	d, ctx, p := setupTestProject(t)
	match := makeIssueWithMetadata(t, d, p.ID, "match", map[string]json.RawMessage{
		"work.attention": json.RawMessage(`"stuck"`),
		"work.branch":    json.RawMessage(`"feature/x"`),
	})
	_ = makeIssueWithMetadata(t, d, p.ID, "partial", map[string]json.RawMessage{
		"work.attention": json.RawMessage(`"stuck"`),
	})

	got, err := d.ListIssues(ctx, db.ListIssuesParams{
		ProjectID: p.ID,
		Status:    "open",
		Meta: []db.MetaFilter{
			{Key: "work.attention", Value: "stuck", HasValue: true},
			{Key: "work.branch"},
		},
	})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, match.ShortID, got[0].ShortID)
}
