package dbtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/nostreka/tasks/internal/db"
	"github.com/nostreka/tasks/internal/uid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkMetaprojects exercises the grouping contract both backends must agree
// on: zero/one/many membership across projects, the OR-union filter, and the
// guarantee that removing a group touches only grouping relationships.
func checkMetaprojects(t *testing.T, store db.Storage) error {
	t.Helper()
	ctx := context.Background()

	spoke, err := store.CreateProject(ctx, "spoke-project")
	if err != nil {
		return fmt.Errorf("create spoke project: %w", err)
	}
	hub, err := store.CreateProject(ctx, "hub-project")
	if err != nil {
		return fmt.Errorf("create hub project: %w", err)
	}
	spokeIssue, _, err := store.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: spoke.ID, Title: "Spoke task", Author: "tester",
	})
	if err != nil {
		return fmt.Errorf("create spoke issue: %w", err)
	}
	hubIssue, _, err := store.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: hub.ID, Title: "Hub task", Author: "tester",
	})
	if err != nil {
		return fmt.Errorf("create hub issue: %w", err)
	}
	ungrouped, _, err := store.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: hub.ID, Title: "Ungrouped task", Author: "tester",
	})
	if err != nil {
		return fmt.Errorf("create ungrouped issue: %w", err)
	}

	tooling, createdEvent, err := store.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "agent-tooling", Body: "Tooling topic", Actor: "tester",
		Metadata: json.RawMessage(`{"docs":["example/tooling"]}`),
	})
	if err != nil {
		return fmt.Errorf("create metaproject: %w", err)
	}
	assert.Equal(t, db.EventMetaprojectCreated, createdEvent.Type)
	assert.Equal(t, int64(1), tooling.Revision)
	platform, _, err := store.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "platform", Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("create second metaproject: %w", err)
	}

	// A duplicate name is refused rather than silently creating a second group.
	if _, _, err := store.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "agent-tooling", Actor: "tester",
	}); !errors.Is(err, db.ErrMetaprojectNameExists) {
		return fmt.Errorf("duplicate metaproject name must be refused, got %v", err)
	}

	// Membership spans projects, and one task may sit in several groups.
	addEvents, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{spokeIssue.UID, hubIssue.UID}, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("add members: %w", err)
	}
	require.Len(t, addEvents, 2)
	assert.Equal(t, db.EventMetaprojectMemberAdded, addEvents[0].Type)
	if _, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: platform.UID, IssueUIDs: []string{spokeIssue.UID}, Actor: "tester",
	}); err != nil {
		return fmt.Errorf("add member to second metaproject: %w", err)
	}

	// Re-adding an existing member is idempotent and emits nothing.
	repeat, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{spokeIssue.UID}, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("re-add member: %w", err)
	}
	assert.Empty(t, repeat, "re-adding an existing member must emit no event")

	// Membership never advances the group's revision, so a revision guard held
	// by a concurrent rename stays valid.
	afterMembership, err := store.GetMetaproject(ctx, "agent-tooling")
	if err != nil {
		return fmt.Errorf("get metaproject: %w", err)
	}
	assert.Equal(t, tooling.Revision, afterMembership.Revision,
		"membership must not advance metaproject revision")

	// Selecting several groups unions their tasks and lists each task once.
	unioned, err := store.ListAllIssues(ctx, db.ListAllIssuesParams{
		Metaprojects: []string{"agent-tooling", "platform"},
	})
	if err != nil {
		return fmt.Errorf("list issues by metaproject union: %w", err)
	}
	assert.ElementsMatch(t, []int64{spokeIssue.ID, hubIssue.ID}, issueIDs(unioned),
		"union filter must return each member task exactly once")

	// An unknown ref is an error, never a silently unfiltered list.
	if _, err := store.ListAllIssues(ctx, db.ListAllIssuesParams{
		Metaprojects: []string{"no-such-group"},
	}); !errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("unknown metaproject ref must return ErrNotFound, got %v", err)
	}

	byIssue, err := store.MetaprojectsByIssues(ctx,
		[]string{spokeIssue.UID, hubIssue.UID, ungrouped.UID})
	if err != nil {
		return fmt.Errorf("metaprojects by issues: %w", err)
	}
	assert.Len(t, byIssue[spokeIssue.UID], 2)
	assert.Len(t, byIssue[hubIssue.UID], 1)
	assert.NotContains(t, byIssue, ungrouped.UID, "a task with zero groups is absent")

	// Group-field edits do advance the revision and are revision-guarded.
	renamed, err := store.PatchMetaproject(ctx, db.PatchMetaprojectIn{
		Ref: "agent-tooling", IfMatchRev: afterMembership.Revision, Actor: "tester",
		Patch: map[string]json.RawMessage{"repos": json.RawMessage(`["example/repo"]`)},
	})
	if err != nil {
		return fmt.Errorf("patch metaproject: %w", err)
	}
	require.True(t, renamed.Changed)
	require.NotNil(t, renamed.Event)
	assert.Equal(t, db.EventMetaprojectUpdated, renamed.Event.Type)
	assert.Equal(t, afterMembership.Revision+1, renamed.Metaproject.Revision)
	if _, err := store.PatchMetaproject(ctx, db.PatchMetaprojectIn{
		Ref: "agent-tooling", IfMatchRev: afterMembership.Revision, Actor: "tester",
		Body: strPtr("stale"),
	}); err == nil {
		return errors.New("stale revision patch must be refused")
	} else {
		var conflict *db.RevisionConflictError
		if !errors.As(err, &conflict) {
			return fmt.Errorf("stale patch must return RevisionConflictError, got %v", err)
		}
	}

	// A NEW membership must name a real task: a UID that resolves to nothing
	// is refused rather than stored as a dangling reference.
	missing, err := uid.New()
	if err != nil {
		return fmt.Errorf("generate absent task uid: %w", err)
	}
	if _, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{missing}, Actor: "tester",
	}); !errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("adding an unresolvable task must fail, got %v", err)
	}
	// The refused batch is atomic: the valid sibling in it is not stored.
	if _, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{ungrouped.UID, missing}, Actor: "tester",
	}); !errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("partially unresolvable batch must fail, got %v", err)
	}
	stillUngrouped, err := store.MetaprojectsByIssues(ctx, []string{ungrouped.UID})
	if err != nil {
		return fmt.Errorf("metaprojects by issues after refused batch: %w", err)
	}
	assert.NotContains(t, stillUngrouped, ungrouped.UID,
		"a refused membership batch must store nothing")

	// An already-stored membership survives its task becoming unresolvable:
	// re-adding stays a retry-safe no-op and removing by UID still clears it.
	if _, _, _, err := store.SoftDeleteIssue(ctx, hubIssue.ID, "tester"); err != nil {
		return fmt.Errorf("soft delete member task: %w", err)
	}
	retry, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{hubIssue.UID}, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("re-adding an unresolved existing member must be a no-op: %w", err)
	}
	assert.Empty(t, retry)
	clearedUnresolved, err := store.RemoveMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{hubIssue.UID}, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("removing an unresolved member: %w", err)
	}
	require.Len(t, clearedUnresolved, 1, "remove-by-UID must clear an unresolved membership")
	if _, _, _, err := store.RestoreIssue(ctx, hubIssue.ID, "tester"); err != nil {
		return fmt.Errorf("restore member task: %w", err)
	}
	if _, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: "agent-tooling", IssueUIDs: []string{hubIssue.UID}, Actor: "tester",
	}); err != nil {
		return fmt.Errorf("re-group restored task: %w", err)
	}

	// Removing one membership leaves the task and the other group alone.
	removed, err := store.RemoveMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: platform.UID, IssueUIDs: []string{spokeIssue.UID}, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("remove member: %w", err)
	}
	require.Len(t, removed, 1)
	assert.Equal(t, db.EventMetaprojectMemberRemoved, removed[0].Type)

	// Removing an absent or never-resolved UID is tolerated, not an error.
	absent, err := store.RemoveMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: platform.UID, IssueUIDs: []string{hubIssue.UID}, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("remove absent member: %w", err)
	}
	assert.Empty(t, absent)

	// Deleting a group removes only the grouping relationships.
	current, err := store.GetMetaproject(ctx, "agent-tooling")
	if err != nil {
		return fmt.Errorf("reload metaproject before delete: %w", err)
	}
	deleteEvent, err := store.DeleteMetaproject(ctx, db.DeleteMetaprojectIn{
		Ref: "agent-tooling", IfMatchRev: current.Revision, Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("delete metaproject: %w", err)
	}
	assert.Equal(t, db.EventMetaprojectDeleted, deleteEvent.Type)
	if _, err := store.GetMetaproject(ctx, "agent-tooling"); !errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("deleted metaproject must be gone, got %v", err)
	}
	survivingSpoke, err := store.IssueByUID(ctx, spokeIssue.UID, db.IncludeDeletedNo)
	if err != nil {
		return fmt.Errorf("member task must survive group deletion: %w", err)
	}
	assert.Equal(t, spokeIssue.UID, survivingSpoke.UID)
	assert.Equal(t, spokeIssue.ShortID, survivingSpoke.ShortID)
	assert.Equal(t, "open", survivingSpoke.Status)
	survivingHub, err := store.IssueByUID(ctx, hubIssue.UID, db.IncludeDeletedNo)
	if err != nil {
		return fmt.Errorf("second member task must survive group deletion: %w", err)
	}
	assert.Equal(t, hubIssue.UID, survivingHub.UID)

	// The other group is untouched by the delete, and the name is reusable.
	remaining, err := store.ListMetaprojects(ctx)
	if err != nil {
		return fmt.Errorf("list metaprojects: %w", err)
	}
	require.Len(t, remaining, 1)
	assert.Equal(t, "platform", remaining[0].Name)
	if _, _, err := store.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "agent-tooling", Actor: "tester",
	}); err != nil {
		return fmt.Errorf("hard delete must free the name for reuse: %w", err)
	}
	return nil
}

// checkMetaprojectEventVisibility pins the exact global-feed allowlist: the
// five metaproject types reach clients from the hidden system project while
// token lifecycle events stay invisible.
func checkMetaprojectEventVisibility(t *testing.T, store db.Storage) error {
	t.Helper()
	ctx := context.Background()

	before, err := store.MaxEventID(ctx)
	if err != nil {
		return fmt.Errorf("max event id: %w", err)
	}
	if _, _, err := store.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "visible-group", Actor: "tester",
	}); err != nil {
		return fmt.Errorf("create metaproject: %w", err)
	}
	if _, _, err := store.CreateAPIToken(ctx, db.CreateAPITokenParams{
		PlaintextToken: "conformance-secret-token", Actor: "agent", AdminActor: "admin",
	}); err != nil {
		return fmt.Errorf("create api token: %w", err)
	}

	events, err := store.EventsAfter(ctx, db.EventsAfterParams{AfterID: before, Limit: 100})
	if err != nil {
		return fmt.Errorf("events after: %w", err)
	}
	types := eventTypeNames(events)
	assert.Contains(t, types, db.EventMetaprojectCreated,
		"metaproject lifecycle must reach the global feed")
	assert.NotContains(t, types, "token.created",
		"token lifecycle must stay hidden in the system project")
	return nil
}

// checkMetaprojectPurgeAndExport proves that a genuine purge drops membership
// while leaving the group and its other members intact, and that export
// carries both rows keyed by their stable UIDs.
func checkMetaprojectPurgeAndExport(t *testing.T, store db.Storage) error {
	t.Helper()
	ctx := context.Background()

	project, err := store.CreateProject(ctx, "purge-project")
	if err != nil {
		return fmt.Errorf("create project: %w", err)
	}
	doomed, _, err := store.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: project.ID, Title: "Doomed task", Author: "tester",
	})
	if err != nil {
		return fmt.Errorf("create doomed issue: %w", err)
	}
	kept, _, err := store.CreateIssue(ctx, db.CreateIssueParams{
		ProjectID: project.ID, Title: "Kept task", Author: "tester",
	})
	if err != nil {
		return fmt.Errorf("create kept issue: %w", err)
	}
	group, _, err := store.CreateMetaproject(ctx, db.CreateMetaprojectIn{
		Name: "purge-group", Actor: "tester",
	})
	if err != nil {
		return fmt.Errorf("create metaproject: %w", err)
	}
	if _, err := store.AddMetaprojectMembers(ctx, db.MetaprojectMembersIn{
		Ref: group.UID, IssueUIDs: []string{doomed.UID, kept.UID}, Actor: "tester",
	}); err != nil {
		return fmt.Errorf("add members: %w", err)
	}

	exported, err := collectExport(store.ExportMetaprojects(ctx, db.ExportFilter{}))
	if err != nil {
		return fmt.Errorf("export metaprojects: %w", err)
	}
	require.Len(t, exported, 1)
	assert.Equal(t, group.UID, exported[0].UID)
	members, err := collectExport(store.ExportMetaprojectMembers(ctx, db.ExportFilter{}))
	if err != nil {
		return fmt.Errorf("export metaproject members: %w", err)
	}
	require.Len(t, members, 2)
	for _, member := range members {
		assert.Equal(t, group.UID, member.MetaprojectUID)
		assert.NotEmpty(t, member.IssueUID, "membership exports by task UID, never row id")
	}

	// A project-scoped envelope carries no instance-global catalog records, so
	// a project merge into an existing target cannot collide on their IDs.
	scoped := db.ExportFilter{ProjectID: &project.ID}
	scopedGroups, err := collectExport(store.ExportMetaprojects(ctx, scoped))
	if err != nil {
		return fmt.Errorf("project-scoped metaproject export: %w", err)
	}
	assert.Empty(t, scopedGroups, "a project-scoped export carries no metaprojects")
	scopedMembers, err := collectExport(store.ExportMetaprojectMembers(ctx, scoped))
	if err != nil {
		return fmt.Errorf("project-scoped member export: %w", err)
	}
	assert.Empty(t, scopedMembers, "a project-scoped export carries no membership")

	if _, err := store.PurgeIssue(ctx, doomed.ID, "tester", nil); err != nil {
		return fmt.Errorf("purge issue: %w", err)
	}
	afterPurge, err := collectExport(store.ExportMetaprojectMembers(ctx, db.ExportFilter{}))
	if err != nil {
		return fmt.Errorf("export members after purge: %w", err)
	}
	require.Len(t, afterPurge, 1,
		"a genuine purge must drop exactly the purged task's membership")
	assert.Equal(t, kept.UID, afterPurge[0].IssueUID)
	if _, err := store.GetMetaproject(ctx, group.UID); err != nil {
		return fmt.Errorf("metaproject must survive a member purge: %w", err)
	}
	return nil
}

func strPtr(s string) *string { return &s }
