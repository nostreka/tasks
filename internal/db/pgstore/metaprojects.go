package pgstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"strconv"
	"strings"

	"github.com/nostreka/tasks/internal/db"
	katauid "github.com/nostreka/tasks/internal/uid"
)

const metaprojectSelect = `SELECT id, uid, name, body, metadata, author, revision,
                                  created_at, updated_at
                             FROM metaprojects`

// pgUniqueViolation is the SQLSTATE for a unique constraint violation.
const pgUniqueViolation = "23505"

// metaprojectQuerier is the read surface shared by *Store and *sql.Tx, so ref
// resolution works both standalone and inside a mutation transaction.
type metaprojectQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func scanMetaproject(row rowScanner) (db.Metaproject, error) {
	var m db.Metaproject
	err := row.Scan(&m.ID, &m.UID, &m.Name, &m.Body, &m.Metadata, &m.Author, &m.Revision,
		(*storedTime)(&m.CreatedAt), (*storedTime)(&m.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return db.Metaproject{}, db.ErrNotFound
	}
	if err != nil {
		return db.Metaproject{}, mapSQLError(err, nil)
	}
	return m, nil
}

// isMetaprojectNameConflict reports a unique violation on the metaproject name
// specifically. A collision on the primary key or UID is an internal invariant
// failure — reporting it as "name already exists" would send a maintainer after
// the wrong cause — so it surfaces as the raw error instead.
func isMetaprojectNameConflict(err error) bool {
	var sqlErr *SQLError
	if errors.As(mapSQLError(err, nil), &sqlErr) {
		return sqlErr.Code == pgUniqueViolation && sqlErr.Constraint == "metaprojects_name_key"
	}
	return false
}

// resolveMetaproject resolves a UID-or-name ref. A 26-character ULID matches
// uid first, everything else matches name exactly.
func resolveMetaproject(ctx context.Context, q metaprojectQuerier, ref string) (db.Metaproject, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return db.Metaproject{}, fmt.Errorf("%w: empty metaproject ref", db.ErrInvalidMetaproject)
	}
	if katauid.Valid(ref) {
		m, err := scanMetaproject(q.QueryRowContext(ctx, metaprojectSelect+` WHERE uid = $1`, ref))
		if err == nil {
			return m, nil
		}
		if !errors.Is(err, db.ErrNotFound) {
			return db.Metaproject{}, err
		}
	}
	return scanMetaproject(q.QueryRowContext(ctx, metaprojectSelect+` WHERE name = $1`, ref))
}

// CreateMetaproject inserts a metaproject and returns it with the
// metaproject.created event committed by the same transaction.
func (s *Store) CreateMetaproject(ctx context.Context, in db.CreateMetaprojectIn) (db.Metaproject, db.Event, error) {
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
	system, err := s.SystemProject(ctx)
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	uid, err := katauid.New()
	if err != nil {
		return db.Metaproject{}, db.Event{}, fmt.Errorf("generate metaproject uid: %w", err)
	}

	var created db.Metaproject
	var event db.Event
	err = s.withSerializableTx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
INSERT INTO metaprojects(uid, name, body, metadata, author)
VALUES($1, $2, $3, $4, $5)
RETURNING id, uid, name, body, metadata, author, revision, created_at, updated_at`,
			uid, name, in.Body, metadata, actor)
		inserted, err := scanMetaproject(row)
		if err != nil {
			if isMetaprojectNameConflict(err) {
				return fmt.Errorf("%w: %q", db.ErrMetaprojectNameExists, name)
			}
			return fmt.Errorf("insert metaproject: %w", err)
		}
		payload, err := json.Marshal(map[string]any{
			"metaproject_uid": inserted.UID,
			"name":            inserted.Name,
			"body":            inserted.Body,
			"metadata":        json.RawMessage(inserted.Metadata),
		})
		if err != nil {
			return fmt.Errorf("marshal metaproject.created payload: %w", err)
		}
		evt, err := s.insertEventTx(ctx, tx, eventInsert{
			ProjectID:   system.ID,
			ProjectUID:  system.UID,
			ProjectName: system.Name,
			Type:        db.EventMetaprojectCreated,
			Actor:       actor,
			Payload:     string(payload),
		})
		if err != nil {
			return err
		}
		created, event = inserted, evt
		return nil
	})
	if err != nil {
		return db.Metaproject{}, db.Event{}, err
	}
	return created, event, nil
}

// GetMetaproject resolves one metaproject by UID or name.
func (s *Store) GetMetaproject(ctx context.Context, ref string) (db.Metaproject, error) {
	return resolveMetaproject(ctx, s, ref)
}

// ListMetaprojects returns every metaproject ordered by name.
func (s *Store) ListMetaprojects(ctx context.Context) ([]db.Metaproject, error) {
	rows, err := s.QueryContext(ctx, metaprojectSelect+` ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list metaprojects: %w", mapSQLError(err, nil))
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
func (s *Store) PatchMetaproject(ctx context.Context, in db.PatchMetaprojectIn) (db.PatchMetaprojectOut, error) {
	var out db.PatchMetaprojectOut
	actor, err := db.ValidateMetaprojectActor(in.Actor)
	if err != nil {
		return out, err
	}
	system, err := s.SystemProject(ctx)
	if err != nil {
		return out, err
	}
	err = s.withSerializableTx(ctx, func(tx *sql.Tx) error {
		out = db.PatchMetaprojectOut{}
		current, err := resolveMetaproject(ctx, tx, in.Ref)
		if err != nil {
			return err
		}
		if current.Revision != in.IfMatchRev {
			return &db.RevisionConflictError{CurrentRevision: current.Revision}
		}
		name := current.Name
		if in.Name != nil {
			if name, err = db.ValidateMetaprojectName(*in.Name); err != nil {
				return err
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
				return fmt.Errorf("%w: %s", db.ErrInvalidMetaproject, mErr)
			}
			metadata = string(merged)
		}
		if name == current.Name && body == current.Body && metadata == string(current.Metadata) {
			out.Metaproject = current
			return nil
		}
		updated, err := scanMetaproject(tx.QueryRowContext(ctx, `
UPDATE metaprojects
   SET name = $1, body = $2, metadata = $3,
       revision = revision + 1,
       updated_at = to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')
 WHERE id = $4
RETURNING id, uid, name, body, metadata, author, revision, created_at, updated_at`,
			name, body, metadata, current.ID))
		if err != nil {
			if isMetaprojectNameConflict(err) {
				return fmt.Errorf("%w: %q", db.ErrMetaprojectNameExists, name)
			}
			return fmt.Errorf("update metaproject: %w", err)
		}
		payload, err := json.Marshal(map[string]any{
			"metaproject_uid": updated.UID,
			"name":            updated.Name,
			"body":            updated.Body,
			"metadata":        json.RawMessage(updated.Metadata),
			"previous_name":   current.Name,
		})
		if err != nil {
			return fmt.Errorf("marshal metaproject.updated payload: %w", err)
		}
		evt, err := s.insertEventTx(ctx, tx, eventInsert{
			ProjectID:   system.ID,
			ProjectUID:  system.UID,
			ProjectName: system.Name,
			Type:        db.EventMetaprojectUpdated,
			Actor:       actor,
			Payload:     string(payload),
		})
		if err != nil {
			return err
		}
		out.Metaproject = updated
		out.Event = &evt
		out.Changed = true
		return nil
	})
	if err != nil {
		return db.PatchMetaprojectOut{}, err
	}
	return out, nil
}

// DeleteMetaproject hard-deletes a metaproject and, through the cascade, its
// membership rows. Member tasks are untouched.
func (s *Store) DeleteMetaproject(ctx context.Context, in db.DeleteMetaprojectIn) (db.Event, error) {
	actor, err := db.ValidateMetaprojectActor(in.Actor)
	if err != nil {
		return db.Event{}, err
	}
	system, err := s.SystemProject(ctx)
	if err != nil {
		return db.Event{}, err
	}
	var event db.Event
	err = s.withSerializableTx(ctx, func(tx *sql.Tx) error {
		current, err := resolveMetaproject(ctx, tx, in.Ref)
		if err != nil {
			return err
		}
		if current.Revision != in.IfMatchRev {
			return &db.RevisionConflictError{CurrentRevision: current.Revision}
		}
		var memberCount int64
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM metaproject_members WHERE metaproject_id = $1`,
			current.ID).Scan(&memberCount); err != nil {
			return fmt.Errorf("count metaproject members: %w", mapSQLError(err, nil))
		}
		// Membership rows follow the parent through ON DELETE CASCADE.
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM metaprojects WHERE id = $1`, current.ID); err != nil {
			return fmt.Errorf("delete metaproject: %w", mapSQLError(err, nil))
		}
		payload, err := json.Marshal(map[string]any{
			"metaproject_uid":      current.UID,
			"name":                 current.Name,
			"removed_member_count": memberCount,
		})
		if err != nil {
			return fmt.Errorf("marshal metaproject.deleted payload: %w", err)
		}
		evt, err := s.insertEventTx(ctx, tx, eventInsert{
			ProjectID:   system.ID,
			ProjectUID:  system.UID,
			ProjectName: system.Name,
			Type:        db.EventMetaprojectDeleted,
			Actor:       actor,
			Payload:     string(payload),
		})
		if err != nil {
			return err
		}
		event = evt
		return nil
	})
	if err != nil {
		return db.Event{}, err
	}
	return event, nil
}

// AddMetaprojectMembers adds every supplied task UID in one transaction.
// Already-present UIDs are skipped and produce no event.
func (s *Store) AddMetaprojectMembers(ctx context.Context, in db.MetaprojectMembersIn) ([]db.Event, error) {
	return s.changeMetaprojectMembers(ctx, in, true)
}

// RemoveMetaprojectMembers removes every supplied task UID in one transaction.
// Absent or unresolved UIDs are tolerated.
func (s *Store) RemoveMetaprojectMembers(ctx context.Context, in db.MetaprojectMembersIn) ([]db.Event, error) {
	return s.changeMetaprojectMembers(ctx, in, false)
}

// memberTaskProjectUID resolves a member task UID to its project UID. found is
// false when no live task in a live project carries that UID — either it never
// existed, it is soft-deleted, or its project is archived.
func memberTaskProjectUID(ctx context.Context, q metaprojectQuerier, issueUID string) (string, bool, error) {
	var projectUID string
	err := q.QueryRowContext(ctx, `
SELECT p.uid FROM issues i
  JOIN projects p ON p.id = i.project_id
 WHERE i.uid = $1 AND i.deleted_at IS NULL AND p.deleted_at IS NULL`, issueUID).Scan(&projectUID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("resolve member task: %w", mapSQLError(err, nil))
	}
	return projectUID, true, nil
}

func (s *Store) changeMetaprojectMembers(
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
	system, err := s.SystemProject(ctx)
	if err != nil {
		return nil, err
	}
	eventType := db.EventMetaprojectMemberRemoved
	if add {
		eventType = db.EventMetaprojectMemberAdded
	}
	var events []db.Event
	err = s.withSerializableTx(ctx, func(tx *sql.Tx) error {
		events = nil
		group, err := resolveMetaproject(ctx, tx, in.Ref)
		if err != nil {
			return err
		}
		for _, uid := range uids {
			var present int
			err := tx.QueryRowContext(ctx,
				`SELECT 1 FROM metaproject_members WHERE metaproject_id=$1 AND issue_uid=$2`,
				group.ID, uid).Scan(&present)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("read metaproject membership: %w", mapSQLError(err, nil))
			}
			alreadyMember := present == 1

			// Adding a member the group already holds is a retry, not a new
			// reference: it stays a no-op even while the task is unresolved.
			if add && alreadyMember {
				continue
			}
			if !add && !alreadyMember {
				continue
			}

			projectUID, taskLive, err := memberTaskProjectUID(ctx, tx, uid)
			if err != nil {
				return err
			}
			// A NEW membership must name a real task. Removal does not:
			// membership deliberately outlives an unresolved UID.
			if add && !taskLive {
				return fmt.Errorf("%w: task %s", db.ErrNotFound, uid)
			}

			if add {
				if _, err := tx.ExecContext(ctx, `
INSERT INTO metaproject_members(metaproject_id, issue_uid, author)
VALUES($1, $2, $3)`, group.ID, uid, actor); err != nil {
					return fmt.Errorf("add metaproject member: %w", mapSQLError(err, nil))
				}
			} else if _, err := tx.ExecContext(ctx,
				`DELETE FROM metaproject_members WHERE metaproject_id=$1 AND issue_uid=$2`,
				group.ID, uid); err != nil {
				return fmt.Errorf("remove metaproject member: %w", mapSQLError(err, nil))
			}

			payload := map[string]any{
				"metaproject_uid": group.UID,
				"name":            group.Name,
				"issue_uid":       uid,
			}
			// project_uid is present whenever the task resolves; a removal
			// clearing an unresolved UID legitimately omits it.
			if taskLive {
				payload["project_uid"] = projectUID
			}
			encoded, err := json.Marshal(payload)
			if err != nil {
				return fmt.Errorf("marshal %s payload: %w", eventType, err)
			}
			evt, err := s.insertEventTx(ctx, tx, eventInsert{
				ProjectID:   system.ID,
				ProjectUID:  system.UID,
				ProjectName: system.Name,
				Type:        eventType,
				Actor:       actor,
				Payload:     string(encoded),
			})
			if err != nil {
				return err
			}
			events = append(events, evt)
		}
		// Membership advances updated_at but never revision.
		if len(events) > 0 {
			if _, err := tx.ExecContext(ctx, `
UPDATE metaprojects
   SET updated_at = to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"')
 WHERE id = $1`, group.ID); err != nil {
				return fmt.Errorf("touch metaproject: %w", mapSQLError(err, nil))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

// MetaprojectsByIssues maps each supplied task UID to its groups.
func (s *Store) MetaprojectsByIssues(ctx context.Context, issueUIDs []string) (map[string][]db.MetaprojectSummary, error) {
	if len(issueUIDs) == 0 {
		return map[string][]db.MetaprojectSummary{}, nil
	}
	placeholders := make([]string, len(issueUIDs))
	args := make([]any, len(issueUIDs))
	for i, uid := range issueUIDs {
		placeholders[i] = "$" + strconv.Itoa(i+1)
		args[i] = uid
	}
	rows, err := s.QueryContext(ctx, `
SELECT mm.issue_uid, m.uid, m.name
  FROM metaproject_members mm
  JOIN metaprojects m ON m.id = mm.metaproject_id
 WHERE mm.issue_uid IN (`+strings.Join(placeholders, ",")+`)
 ORDER BY mm.issue_uid, m.name`, args...)
	if err != nil {
		return nil, fmt.Errorf("metaprojects by issues: %w", mapSQLError(err, nil))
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
// filter. Several refs union (OR) and the IN subquery deduplicates. An
// unresolvable ref is an error, never a silently wider result. nextArg is the
// 1-based index of the next free placeholder.
func metaprojectFilterClause(
	ctx context.Context, q metaprojectQuerier, refs []string, column string, nextArg int,
) (string, []any, error) {
	args := make([]any, 0, len(refs))
	placeholders := make([]string, 0, len(refs))
	for i, ref := range refs {
		group, err := resolveMetaproject(ctx, q, ref)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return "", nil, fmt.Errorf("%w: metaproject %q", db.ErrNotFound, ref)
			}
			return "", nil, err
		}
		args = append(args, group.ID)
		placeholders = append(placeholders, "$"+strconv.Itoa(nextArg+i))
	}
	clause := column + ` IN (SELECT issue_uid FROM metaproject_members
                             WHERE metaproject_id IN (` + strings.Join(placeholders, ",") + `))`
	return clause, args, nil
}

// systemProjectEventVisibility builds the event-feed predicate that hides the
// system project's events except the exact instance-global allowlist. Token
// lifecycle events are not on that list and stay hidden. nextArg is the 1-based
// index of the next free placeholder.
func systemProjectEventVisibility(nextArg int) (string, []any) {
	visible := db.SystemProjectVisibleEventTypes()
	args := make([]any, 0, len(visible)+1)
	args = append(args, db.SystemProjectName)
	placeholders := make([]string, len(visible))
	for i, t := range visible {
		placeholders[i] = "$" + strconv.Itoa(nextArg+1+i)
		args = append(args, t)
	}
	return `(p.name <> $` + strconv.Itoa(nextArg) +
		` OR e.type IN (` + strings.Join(placeholders, ",") + `))`, args
}

// Metaprojects are instance-global: they name a catalog entry, not part of any
// one project. A project-scoped envelope therefore carries none of them — a
// project merge into an existing target has no offset to remap their IDs with,
// and importing another instance's catalog as a side effect of moving one
// project would be wrong. A full export (ProjectID nil) carries everything.
func (s *Store) ExportMetaprojects(ctx context.Context, filter db.ExportFilter) iter.Seq2[db.MetaprojectExport, error] {
	if filter.ProjectID != nil {
		return func(yield func(db.MetaprojectExport, error) bool) {}
	}
	return streamExportRows(ctx, s, "metaprojects", metaprojectSelect+` ORDER BY id ASC`, nil,
		func(rows *sql.Rows) (db.MetaprojectExport, error) {
			var record db.MetaprojectExport
			if err := rows.Scan(&record.ID, &record.UID, &record.Name, &record.Body,
				&record.Metadata, &record.Author, &record.Revision,
				&record.CreatedAt, &record.UpdatedAt); err != nil {
				return db.MetaprojectExport{}, pgExportScanError("metaproject", err)
			}
			return record, nil
		})
}

// ExportMetaprojectMembers streams membership rows keyed by the two stable
// UIDs. Scoped exports omit them for the reason given on ExportMetaprojects.
func (s *Store) ExportMetaprojectMembers(ctx context.Context, filter db.ExportFilter) iter.Seq2[db.MetaprojectMemberExport, error] {
	if filter.ProjectID != nil {
		return func(yield func(db.MetaprojectMemberExport, error) bool) {}
	}
	query := `SELECT m.uid, mm.issue_uid, mm.author, mm.created_at
            FROM metaproject_members mm
            JOIN metaprojects m ON m.id = mm.metaproject_id
           ORDER BY m.uid, mm.issue_uid`
	return streamExportRows(ctx, s, "metaproject_members", query, nil,
		func(rows *sql.Rows) (db.MetaprojectMemberExport, error) {
			var record db.MetaprojectMemberExport
			if err := rows.Scan(&record.MetaprojectUID, &record.IssueUID,
				&record.Author, &record.CreatedAt); err != nil {
				return db.MetaprojectMemberExport{}, pgExportScanError("metaproject_member", err)
			}
			return record, nil
		})
}
