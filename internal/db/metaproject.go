package db

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	katauid "github.com/nostreka/tasks/internal/uid"
)

// Metaproject event types. All five are written in the hidden system project
// because a metaproject spans projects and belongs to no single one. They are
// instance-local grouping records: they never enter a project's federation
// push queue and never claim that a task itself changed.
const (
	EventMetaprojectCreated       = "metaproject.created"
	EventMetaprojectUpdated       = "metaproject.updated"
	EventMetaprojectDeleted       = "metaproject.deleted"
	EventMetaprojectMemberAdded   = "metaproject.member_added"
	EventMetaprojectMemberRemoved = "metaproject.member_removed"
)

// systemProjectVisibleEventTypes is the exact allowlist of system-project
// event types that reach the global client feed. Every other system-project
// event — token lifecycle in particular — stays hidden behind the
// SystemProjectName predicate in EventsAfter and EventsInWindow.
//
// Keep this list minimal and instance-global by nature: an entry here is a
// deliberate decision that clients must observe the event to keep a global
// catalog read fresh.
var systemProjectVisibleEventTypes = []string{
	EventMetaprojectCreated,
	EventMetaprojectUpdated,
	EventMetaprojectDeleted,
	EventMetaprojectMemberAdded,
	EventMetaprojectMemberRemoved,
}

// SystemProjectVisibleEventTypes returns the system-project event types that
// both backends must expose through the global event feed. The returned slice
// is detached from the package registry and ordered for stable SQL binding.
func SystemProjectVisibleEventTypes() []string {
	return append([]string(nil), systemProjectVisibleEventTypes...)
}

// Metaproject errors.
var (
	// ErrInvalidMetaproject reports rejected metaproject input: an empty or
	// malformed name, metadata that is not a JSON object, or a member
	// reference that is not a 26-character ULID.
	ErrInvalidMetaproject = errors.New("invalid metaproject")
	// ErrMetaprojectNameExists reports a create or rename colliding with an
	// existing metaproject name. Names are globally unique; deletion is a hard
	// delete, so a removed name becomes immediately reusable.
	ErrMetaprojectNameExists = errors.New("metaproject name already exists")
)

// ValidateMetaprojectName applies the same rules as the schema CHECKs so a
// caller gets ErrInvalidMetaproject instead of a raw constraint failure. Both
// backends share it so their accepted input cannot diverge.
func ValidateMetaprojectName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("%w: name must not be empty", ErrInvalidMetaproject)
	}
	if strings.Contains(trimmed, "#") {
		return "", fmt.Errorf("%w: name must not contain '#'", ErrInvalidMetaproject)
	}
	return trimmed, nil
}

// ValidateMetaprojectActor rejects an empty attributed actor.
func ValidateMetaprojectActor(actor string) (string, error) {
	trimmed := strings.TrimSpace(actor)
	if trimmed == "" {
		return "", fmt.Errorf("%w: actor must not be empty", ErrInvalidMetaproject)
	}
	return trimmed, nil
}

// NormalizeMetaprojectMetadata canonicalizes metadata to a JSON object string
// and rejects anything that is not one, matching the metadata CHECK on both
// backends. It reuses ApplyMetadataPatch with an empty patch so absent, null
// and whitespace-padded-null inputs all normalize to "{}" — returning the raw
// bytes instead would hand the schema a non-object and surface as a generic
// write failure rather than a validation error.
func NormalizeMetaprojectMetadata(raw json.RawMessage) (string, error) {
	normalized, err := ApplyMetadataPatch(raw, nil)
	if err != nil {
		return "", fmt.Errorf("%w: metadata must be a JSON object", ErrInvalidMetaproject)
	}
	return string(normalized), nil
}

// NormalizeMetaprojectMemberUIDs validates and de-duplicates requested task
// UIDs, preserving caller order so emitted events are deterministic.
func NormalizeMetaprojectMemberUIDs(uids []string) ([]string, error) {
	seen := make(map[string]struct{}, len(uids))
	out := make([]string, 0, len(uids))
	for _, raw := range uids {
		uid := strings.TrimSpace(raw)
		if !katauid.Valid(uid) {
			return nil, fmt.Errorf("%w: %q is not a task UID", ErrInvalidMetaproject, raw)
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no task UIDs supplied", ErrInvalidMetaproject)
	}
	return out, nil
}

// Metaproject is one Kata-owned grouping identity. It spans projects: it has
// no project_id, and its members may live in any project. It carries no
// execution, filesystem, or document state — documents and repositories are
// referenced opaquely through Metadata.
//
// Deletion is a hard delete. There is no deleted_at, archive, or restore: the
// grouping relationships disappear and the tasks are untouched.
type Metaproject struct {
	ID        int64     `json:"id"`
	UID       string    `json:"uid"`
	Name      string    `json:"name"`
	Body      string    `json:"body"`
	Metadata  JSONBlob  `json:"metadata"`
	Author    string    `json:"author"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MetaprojectSummary is the compact form returned alongside issues, so a task
// can render its groups without a second round trip.
type MetaprojectSummary struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

// CreateMetaprojectIn holds inputs for CreateMetaproject. Empty Metadata is
// stored as an empty JSON object.
type CreateMetaprojectIn struct {
	Name     string
	Body     string
	Actor    string
	Metadata json.RawMessage
}

// PatchMetaprojectIn holds a revision-guarded metaproject update. Nil Name and
// Body leave those fields untouched. Patch is a per-key metadata merge with
// the same semantics as issue and project metadata: a key set to JSON null is
// removed, unmentioned keys are preserved.
//
// IfMatchRev guards the metaproject's own fields only. Membership changes never
// advance Revision (see MetaprojectMembersIn), so a concurrent member add can
// never invalidate a pending rename or delete.
type PatchMetaprojectIn struct {
	Ref        string
	IfMatchRev int64
	Actor      string
	Name       *string
	Body       *string
	Patch      map[string]json.RawMessage
}

// PatchMetaprojectOut carries results from a successful PatchMetaproject call.
// Event is nil and Changed is false when the patch was a no-op; no event is
// written in that case.
type PatchMetaprojectOut struct {
	Metaproject Metaproject
	Event       *Event
	Changed     bool
}

// DeleteMetaprojectIn holds the revision-guarded metaproject deletion input.
// Deleting removes the metaproject row and its membership rows, and nothing
// else: member tasks keep their UID, status, history, claims and evidence.
type DeleteMetaprojectIn struct {
	Ref        string
	IfMatchRev int64
	Actor      string
}

// MetaprojectMembersIn holds an atomic, idempotent membership change.
//
// Membership is keyed by issue UID and holds no foreign key to issues. A UID
// that does not currently resolve to a live task stays stored: a federated
// replica rebuilds its projection by deleting and re-folding issue rows, and
// the same UIDs return. Reads inner-join current tasks, so an unresolved UID
// is simply invisible until its task exists again. Only an explicit removal,
// metaproject deletion, or a genuine purge of that exact task deletes the row.
//
// Add is idempotent: a UID already in the group produces no row change and no
// event. Remove tolerates UIDs that are absent or unresolved. The returned
// events therefore cover only the UIDs that actually changed, and may be empty.
// Membership touches the metaproject's updated_at but never its revision,
// matching how a label touches an issue without advancing issues.revision.
type MetaprojectMembersIn struct {
	Ref       string
	IssueUIDs []string
	Actor     string
}
