package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/nostreka/tasks/internal/db"
	katauid "github.com/nostreka/tasks/internal/uid"
)

const metaprojectSelect = `SELECT id, uid, name, body, metadata, author, revision,
                                  CAST(created_at AS TEXT), CAST(updated_at AS TEXT)
                             FROM metaprojects`

func scanMetaproject(row interface{ Scan(...any) error }) (db.Metaproject, error) {
	var m db.Metaproject
	var metadata, createdAt, updatedAt string
	if err := row.Scan(&m.ID, &m.UID, &m.Name, &m.Body, &metadata,
		&m.Author, &m.Revision, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return db.Metaproject{}, db.ErrNotFound
		}
		return db.Metaproject{}, err
	}
	m.Metadata = db.JSONBlob(metadata)
	var err error
	if m.CreatedAt, err = parseSQLiteTimestamp(createdAt); err != nil {
		return db.Metaproject{}, err
	}
	if m.UpdatedAt, err = parseSQLiteTimestamp(updatedAt); err != nil {
		return db.Metaproject{}, err
	}
	return m, nil
}

// resolveMetaprojectTx resolves a UID-or-name ref to its row. A 26-character
// ULID is matched against uid first so a metaproject named like another's UID
// can never shadow it; everything else matches name exactly.
func resolveMetaprojectTx(ctx context.Context, q sqlReader, ref string) (db.Metaproject, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return db.Metaproject{}, fmt.Errorf("%w: empty metaproject ref", db.ErrInvalidMetaproject)
	}
	if katauid.Valid(ref) {
		m, err := scanMetaproject(q.QueryRowContext(ctx, metaprojectSelect+` WHERE uid = ?`, ref))
		if err == nil {
			return m, nil
		}
		if !errors.Is(err, db.ErrNotFound) {
			return db.Metaproject{}, err
		}
	}
	return scanMetaproject(q.QueryRowContext(ctx, metaprojectSelect+` WHERE name = ?`, ref))
}

// isMetaprojectNameConflict reports a unique violation on the metaproject name
// specifically. A collision on the row id or UID is an internal invariant
// failure — reporting it as "name already exists" would send a maintainer after
// the wrong cause — so it surfaces as the raw error instead.
func isMetaprojectNameConflict(err error) bool {
	return isUniqueConstraint(err) && strings.Contains(err.Error(), "metaprojects.name")
}

// CreateMetaproject inserts a metaproject and returns it with the
// metaproject.created event committed by the same transaction.
func (d *Store) CreateMetaproject(ctx context.Context, in db.CreateMetaprojectIn) (db.Metaproject, db.Event, error) {
	return retryWrite2(ctx, d, func() (db.Metaproject, db.Event, error) {
		return d.createMetaproject(ctx, in)
	})
}

func (d *Store) createMetaproject(ctx context.Context, in db.CreateMetaprojectIn) (db.Metaproject, db.Event, error) {
	name, err := db.ValidateMetaprojectName(in.Name)
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	actor, err := db.ValidateMetaprojectActor(in.Actor)
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	metadata, err := db.NormalizeMetaprojectMetadata(in.Metadata)
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	sys, err := d.SystemProject(ctx)
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	uid, err := katauid.New()
	if err != nil {
		return db.Metaproject{}, db.Event{}, fmt.Errorf("generate metaproject uid: %w", err)
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return db.Metaproject{}, db.Event{}, fmt.Errorf("begin create metaproject: %w", err)
	}
	defer rollbackUnlessCommitted(tx)

	res, err := tx.ExecContext(ctx, `
		INSERT INTO metaprojects(uid, name, body, metadata, author)
		VALUES(?, ?, ?, ?, ?)`,
		uid, name, in.Body, metadata, actor)
	if err != nil {
		if isUniqueConstraint(err) {
			return db.Metaproject{}, db.Event{}, fmt.Errorf("%w: %q", db.ErrMetaprojectNameExists, name)
		}
		return db.Metaproject{}, db.Event{}, fmt.Errorf("insert metaproject: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return db.Metaproject{}, db.Event{}, fmt.Errorf("metaproject last id: %w", err)
	}
	created, err := scanMetaproject(tx.QueryRowContext(ctx, metaprojectSelect+` WHERE id = ?`, id))
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	payload, err := json.Marshal(map[string]any{
		"metaproject_uid": created.UID,
		"name":            created.Name,
		"body":            created.Body,
		"metadata":        json.RawMessage(created.Metadata),
	})
	if err != nil {
		return db.Metaproject{}, db.Event{}, fmt.Errorf("marshal metaproject.created payload: %w", err)
	}
	evt, err := d.insertEventTx(ctx, tx, eventInsert{
		ProjectID:   sys.ID,
		ProjectName: sys.Name,
		Type:        db.EventMetaprojectCreated,
		Actor:       actor,
		Payload:     string(payload),
	})
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return db.Metaproject{}, db.Event{}, fmt.Errorf("commit create metaproject: %w", err)
	}
	return created, evt, nil
}

// GetMetaproject resolves one metaproject by UID or name.
func (d *Store) GetMetaproject(ctx context.Context, ref string) (db.Metaproject, error) {
	return resolveMetaprojectTx(ctx, d.readQ, ref)
}

// ListMetaprojects returns every metaproject ordered by name.
func (d *Store) ListMetaprojects(ctx context.Context) ([]db.Metaproject, error) {
	rows, err := d.readQ.QueryContext(ctx, metaprojectSelect+` ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list metaprojects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []db.Metaproject
	for rows.Next() {
		m, err := scanMetaproject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// PatchMetaproject applies a revision-guarded update to the metaproject's own
// fields. Membership is untouched and never affects the guard.
func (d *Store) PatchMetaproject(ctx context.Context, in db.PatchMetaprojectIn) (db.PatchMetaprojectOut, error) {
	return retryWrite1(ctx, d, func() (db.PatchMetaprojectOut, error) {
		return d.patchMetaproject(ctx, in)
	})
}

func (d *Store) patchMetaproject(ctx context.Context, in db.PatchMetaprojectIn) (db.PatchMetaprojectOut, error) {
	var out db.PatchMetaprojectOut
	actor, err := db.ValidateMetaprojectActor(in.Actor)
	if err != nil {
		return out, err
	}
	sys, err := d.SystemProject(ctx)
	if err != nil {
		return out, err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("begin patch metaproject: %w", err)
	}
	defer rollbackUnlessCommitted(tx)

	current, err := resolveMetaprojectTx(ctx, tx, in.Ref)
	if err != nil {
		return out, err
	}
	if current.Revision != in.IfMatchRev {
		return out, &db.RevisionConflictError{CurrentRevision: current.Revision}
	}

	name := current.Name
	if in.Name != nil {
		if name, err = db.ValidateMetaprojectName(*in.Name); err != nil {
			return out, err
		}
	}
	body := current.Body
	if in.Body != nil {
		body = *in.Body
	}
	metadata := string(current.Metadata)
	if len(in.Patch) > 0 {
		merged, mErr := db.ApplyMetadataPatch(json.RawMessage(current.Metadata), in.Patch)
		if mErr != nil {
			return out, fmt.Errorf("%w: %s", db.ErrInvalidMetaproject, mErr)
		}
		metadata = string(merged)
	}

	if name == current.Name && body == current.Body && metadata == string(current.Metadata) {
		if err := tx.Commit(); err != nil {
			return out, fmt.Errorf("commit metaproject no-op patch: %w", err)
		}
		out.Metaproject = current
		return out, nil
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE metaprojects
		   SET name = ?, body = ?, metadata = ?,
		       revision = revision + 1,
		       updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE id = ?`,
		name, body, metadata, current.ID); err != nil {
		if isMetaprojectNameConflict(err) {
			return out, fmt.Errorf("%w: %q", db.ErrMetaprojectNameExists, name)
		}
		return out, fmt.Errorf("update metaproject: %w", err)
	}
	updated, err := scanMetaproject(tx.QueryRowContext(ctx, metaprojectSelect+` WHERE id = ?`, current.ID))
	if err != nil {
		return out, err
	}
	payload, err := json.Marshal(map[string]any{
		"metaproject_uid": updated.UID,
		"name":            updated.Name,
		"body":            updated.Body,
		"metadata":        json.RawMessage(updated.Metadata),
		"previous_name":   current.Name,
	})
	if err != nil {
		return out, fmt.Errorf("marshal metaproject.updated payload: %w", err)
	}
	evt, err := d.insertEventTx(ctx, tx, eventInsert{
		ProjectID:   sys.ID,
		ProjectName: sys.Name,
		Type:        db.EventMetaprojectUpdated,
		Actor:       actor,
		Payload:     string(payload),
	})
	if err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("commit patch metaproject: %w", err)
	}
	out.Metaproject = updated
	out.Event = &evt
	out.Changed = true
	return out, nil
}

// DeleteMetaproject hard-deletes a metaproject and, through the cascade, its
// membership rows. Member tasks are untouched.
func (d *Store) DeleteMetaproject(ctx context.Context, in db.DeleteMetaprojectIn) (db.Event, error) {
	return retryWrite1(ctx, d, func() (db.Event, error) {
		return d.deleteMetaproject(ctx, in)
	})
}

func (d *Store) deleteMetaproject(ctx context.Context, in db.DeleteMetaprojectIn) (db.Event, error) {
	actor, err := db.ValidateMetaprojectActor(in.Actor)
	if err != nil {
		return db.Event{}, err
	}
	sys, err := d.SystemProject(ctx)
	if err != nil {
		return db.Event{}, err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return db.Event{}, fmt.Errorf("begin delete metaproject: %w", err)
	}
	defer rollbackUnlessCommitted(tx)

	current, err := resolveMetaprojectTx(ctx, tx, in.Ref)
	if err != nil {
		return db.Event{}, err
	}
	if current.Revision != in.IfMatchRev {
		return db.Event{}, &db.RevisionConflictError{CurrentRevision: current.Revision}
	}

	var memberCount int64
	if err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM metaproject_members WHERE metaproject_id = ?`,
		current.ID).Scan(&memberCount); err != nil {
		return db.Event{}, fmt.Errorf("count metaproject members: %w", err)
	}
	// Membership rows go with the parent through ON DELETE CASCADE; deleting
	// them explicitly first would make the cascade contract untested in
	// production while still being relied on by the purge paths.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM metaprojects WHERE id = ?`, current.ID); err != nil {
		return db.Event{}, fmt.Errorf("delete metaproject: %w", err)
	}
	payload, err := json.Marshal(map[string]any{
		"metaproject_uid":      current.UID,
		"name":                 current.Name,
		"removed_member_count": memberCount,
	})
	if err != nil {
		return db.Event{}, fmt.Errorf("marshal metaproject.deleted payload: %w", err)
	}
	evt, err := d.insertEventTx(ctx, tx, eventInsert{
		ProjectID:   sys.ID,
		ProjectName: sys.Name,
		Type:        db.EventMetaprojectDeleted,
		Actor:       actor,
		Payload:     string(payload),
	})
	if err != nil {
		return db.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return db.Event{}, fmt.Errorf("commit delete metaproject: %w", err)
	}
	return evt, nil
}

// AddMetaprojectMembers adds every supplied task UID to the group in one
// transaction. Already-present UIDs are silently skipped and produce no event.
func (d *Store) AddMetaprojectMembers(ctx context.Context, in db.MetaprojectMembersIn) ([]db.Event, error) {
	return retryWrite1(ctx, d, func() ([]db.Event, error) {
		return d.changeMetaprojectMembers(ctx, in, true)
	})
}

// RemoveMetaprojectMembers removes every supplied task UID from the group in
// one transaction. Absent or unresolved UIDs are tolerated.
func (d *Store) RemoveMetaprojectMembers(ctx context.Context, in db.MetaprojectMembersIn) ([]db.Event, error) {
	return retryWrite1(ctx, d, func() ([]db.Event, error) {
		return d.changeMetaprojectMembers(ctx, in, false)
	})
}

// memberTaskProjectUID resolves a member task UID to its project UID. found is
// false when no live task in a live project carries that UID — either it never
// existed, it is soft-deleted, or its project is archived.
func memberTaskProjectUID(ctx context.Context, q sqlReader, issueUID string) (string, bool, error) {
	var projectUID string
	err := q.QueryRowContext(ctx, `
		SELECT p.uid
		  FROM issues i
		  JOIN projects p ON p.id = i.project_id
		 WHERE i.uid = ? AND i.deleted_at IS NULL AND p.deleted_at IS NULL`,
		issueUID).Scan(&projectUID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("resolve member task: %w", err)
	}
	return projectUID, true, nil
}

func (d *Store) changeMetaprojectMembers(
	ctx context.Context, in db.MetaprojectMembersIn, add bool,
) ([]db.Event, error) {
	actor, err := db.ValidateMetaprojectActor(in.Actor)
	if err != nil {
		return nil, err
	}
	uids, err := db.NormalizeMetaprojectMemberUIDs(in.IssueUIDs)
	if err != nil {
		return nil, err
	}
	sys, err := d.SystemProject(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin metaproject membership change: %w", err)
	}
	defer rollbackUnlessCommitted(tx)

	group, err := resolveMetaprojectTx(ctx, tx, in.Ref)
	if err != nil {
		return nil, err
	}

	eventType := db.EventMetaprojectMemberRemoved
	if add {
		eventType = db.EventMetaprojectMemberAdded
	}
	var events []db.Event
	for _, uid := range uids {
		var present int
		if err := tx.QueryRowContext(ctx,
			`SELECT 1 FROM metaproject_members WHERE metaproject_id = ? AND issue_uid = ?`,
			group.ID, uid).Scan(&present); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("read metaproject membership: %w", err)
		}
		alreadyMember := present == 1

		// Adding a member the group already holds is a retry, not a new
		// reference: it stays a no-op even while the task is unresolved, so a
		// replayed request cannot fail against a replica mid-rebuild.
		if add && alreadyMember {
			continue
		}
		if !add && !alreadyMember {
			continue
		}

		projectUID, taskLive, err := memberTaskProjectUID(ctx, tx, uid)
		if err != nil {
			return nil, err
		}
		// A NEW membership must name a real task. Removal does not: membership
		// deliberately outlives an unresolved UID, and the whole point of
		// remove-by-UID is to clear one.
		if add && !taskLive {
			return nil, fmt.Errorf("%w: task %s", db.ErrNotFound, uid)
		}

		if add {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO metaproject_members(metaproject_id, issue_uid, author)
				VALUES(?, ?, ?)`, group.ID, uid, actor); err != nil {
				return nil, fmt.Errorf("add metaproject member: %w", err)
			}
		} else if _, err := tx.ExecContext(ctx,
			`DELETE FROM metaproject_members WHERE metaproject_id = ? AND issue_uid = ?`,
			group.ID, uid); err != nil {
			return nil, fmt.Errorf("remove metaproject member: %w", err)
		}

		payload := map[string]any{
			"metaproject_uid": group.UID,
			"name":            group.Name,
			"issue_uid":       uid,
		}
		// project_uid is present whenever the task resolves; a removal that
		// clears an unresolved UID legitimately omits it.
		if taskLive {
			payload["project_uid"] = projectUID
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal %s payload: %w", eventType, err)
		}
		evt, err := d.insertEventTx(ctx, tx, eventInsert{
			ProjectID:   sys.ID,
			ProjectName: sys.Name,
			Type:        eventType,
			Actor:       actor,
			Payload:     string(encoded),
		})
		if err != nil {
			return nil, err
		}
		events = append(events, evt)
	}

	// Membership advances updated_at but never revision: a concurrent member
	// change must not invalidate a pending rename or revision-guarded delete.
	if len(events) > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE metaprojects
			   SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
			 WHERE id = ?`, group.ID); err != nil {
			return nil, fmt.Errorf("touch metaproject: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit metaproject membership change: %w", err)
	}
	return events, nil
}

// MetaprojectsByIssues maps each supplied task UID to its groups. Task UIDs
// with no membership are absent from the result.
func (d *Store) MetaprojectsByIssues(ctx context.Context, issueUIDs []string) (map[string][]db.MetaprojectSummary, error) {
	if len(issueUIDs) == 0 {
		return map[string][]db.MetaprojectSummary{}, nil
	}
	placeholders := make([]string, len(issueUIDs))
	args := make([]any, len(issueUIDs))
	for i, uid := range issueUIDs {
		placeholders[i] = "?"
		args[i] = uid
	}
	rows, err := d.readQ.QueryContext(ctx, `
		SELECT mm.issue_uid, m.uid, m.name
		  FROM metaproject_members mm
		  JOIN metaprojects m ON m.id = mm.metaproject_id
		 WHERE mm.issue_uid IN (`+strings.Join(placeholders, ",")+`)
		 ORDER BY mm.issue_uid, m.name`, args...)
	if err != nil {
		return nil, fmt.Errorf("metaprojects by issues: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string][]db.MetaprojectSummary)
	for rows.Next() {
		var issueUID string
		var summary db.MetaprojectSummary
		if err := rows.Scan(&issueUID, &summary.UID, &summary.Name); err != nil {
			return nil, err
		}
		out[issueUID] = append(out[issueUID], summary)
	}
	return out, rows.Err()
}

// metaprojectFilterClause builds the issue-list predicate for a metaproject
// filter. Several refs union (OR) and the IN subquery deduplicates, so a task
// in more than one selected group is still listed once. An unresolvable ref is
// an error rather than a silently wider result.
func metaprojectFilterClause(ctx context.Context, q sqlReader, refs []string, column string) (string, []any, error) {
	ids := make([]any, 0, len(refs))
	for _, ref := range refs {
		group, err := resolveMetaprojectTx(ctx, q, ref)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return "", nil, fmt.Errorf("%w: metaproject %q", db.ErrNotFound, ref)
			}
			return "", nil, err
		}
		ids = append(ids, group.ID)
	}
	placeholders := make([]string, len(ids))
	for i := range ids {
		placeholders[i] = "?"
	}
	clause := column + ` IN (SELECT issue_uid FROM metaproject_members
	                          WHERE metaproject_id IN (` + strings.Join(placeholders, ",") + `))`
	return clause, ids, nil
}

// systemProjectEventVisibility builds the event-feed predicate that hides the
// hidden system project's events from clients, except the exact instance-global
// types on db.SystemProjectVisibleEventTypes(). Token lifecycle events are not
// on that list and therefore stay hidden, as does any future system event added
// without a deliberate allowlist entry.
func systemProjectEventVisibility() (string, []any) {
	visible := db.SystemProjectVisibleEventTypes()
	args := make([]any, 0, len(visible)+1)
	args = append(args, db.SystemProjectName)
	placeholders := make([]string, len(visible))
	for i, t := range visible {
		placeholders[i] = "?"
		args = append(args, t)
	}
	return `(p.name <> ? OR e.type IN (` + strings.Join(placeholders, ",") + `))`, args
}

// Metaprojects are instance-global: they name a catalog entry, not part of any
// one project. A project-scoped envelope therefore carries none of them — a
// project merge into an existing target has no offset to remap their IDs with,
// and importing another instance's catalog as a side effect of moving one
// project would be wrong. A full export (ProjectID nil) carries everything.
func (d *Store) ExportMetaprojects(ctx context.Context, f db.ExportFilter) iter.Seq2[db.MetaprojectExport, error] {
	if f.ProjectID != nil {
		return func(yield func(db.MetaprojectExport, error) bool) {}
	}
	return streamRows(ctx, d.readQ, "metaprojects", metaprojectSelect+` ORDER BY id ASC`, nil,
		func(rows *sql.Rows) (db.MetaprojectExport, error) {
			var rec db.MetaprojectExport
			if err := rows.Scan(&rec.ID, &rec.UID, &rec.Name, &rec.Body, &rec.Metadata,
				&rec.Author, &rec.Revision, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
				return db.MetaprojectExport{}, err
			}
			return rec, nil
		})
}

// ExportMetaprojectMembers streams membership rows keyed by the two stable
// UIDs. Scoped exports omit them for the reason given on ExportMetaprojects.
func (d *Store) ExportMetaprojectMembers(ctx context.Context, f db.ExportFilter) iter.Seq2[db.MetaprojectMemberExport, error] {
	if f.ProjectID != nil {
		return func(yield func(db.MetaprojectMemberExport, error) bool) {}
	}
	query := `SELECT m.uid, mm.issue_uid, mm.author, CAST(mm.created_at AS TEXT)
	            FROM metaproject_members mm
	            JOIN metaprojects m ON m.id = mm.metaproject_id
	           ORDER BY m.uid, mm.issue_uid`
	return streamRows(ctx, d.readQ, "metaproject_members", query, nil,
		func(rows *sql.Rows) (db.MetaprojectMemberExport, error) {
			var rec db.MetaprojectMemberExport
			if err := rows.Scan(&rec.MetaprojectUID, &rec.IssueUID, &rec.Author, &rec.CreatedAt); err != nil {
				return db.MetaprojectMemberExport{}, err
			}
			return rec, nil
		})
}
