package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
)

// QueueRepository persists support-queue definitions (WI-1603). Queues are
// scoped to a collection or, when collectionID is nil, to the workspace
// default view.
type QueueRepository struct {
	db database.Database
}

// NewQueueRepository creates a queue repository.
func NewQueueRepository(db database.Database) *QueueRepository {
	return &QueueRepository{db: db}
}

const queueColumns = `id, workspace_id, collection_id, name, ql_query, filter_state,
	position, created_by, builtin_key, is_hidden, group_id, description, created_at, updated_at`

// queueScopeClause builds the WHERE fragment for a queue scope. A nil
// collectionID selects the workspace default view (collection_id IS NULL). A
// collection scope is identified by collection_id alone so a collection that
// spans multiple workspaces keeps one set of views. Queue groups share the
// same scope columns.
func queueScopeClause(workspaceID int, collectionID *int) (where string, args []any) {
	if collectionID == nil {
		return "workspace_id = ? AND collection_id IS NULL", []any{workspaceID}
	}
	return "collection_id = ?", []any{*collectionID}
}

// nullableWorkspaceID maps the zero value to SQL NULL so a collection scope
// with no single workspace stores no workspace reference.
func nullableWorkspaceID(id int) any {
	if id <= 0 {
		return nil
	}
	return id
}

// ListByScope returns every queue row in the scope ordered by position, id.
// The result mixes custom queues and built-in override rows; callers split
// them on BuiltinKey.
func (r *QueueRepository) ListByScope(workspaceID int, collectionID *int) ([]models.Queue, error) {
	where, args := queueScopeClause(workspaceID, collectionID)
	rows, err := r.db.Query(
		"SELECT "+queueColumns+" FROM queues WHERE "+where+" ORDER BY position, id", args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list queues: %w", err)
	}
	defer func() { _ = rows.Close() }()
	result := []models.Queue{}
	for rows.Next() {
		q, err := scanQueue(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, q)
	}
	return result, rows.Err()
}

// GetByID loads one queue by primary key. Returns ErrNotFound when missing.
func (r *QueueRepository) GetByID(id int) (*models.Queue, error) {
	return r.getQueue("id = ?", id)
}

// GetByBuiltinKey loads the dismissal or override row for a built-in preset
// in the scope. Returns ErrNotFound when the preset is not overridden.
func (r *QueueRepository) GetByBuiltinKey(workspaceID int, collectionID *int, builtinKey string) (*models.Queue, error) {
	where, args := queueScopeClause(workspaceID, collectionID)
	return r.getQueue(where+" AND builtin_key = ?", append(args, builtinKey)...)
}

func (r *QueueRepository) getQueue(where string, args ...any) (*models.Queue, error) {
	q, err := scanQueue(r.db.QueryRow("SELECT "+queueColumns+" FROM queues WHERE "+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &q, nil
}

// NextPosition returns the position after the last queue in the scope, used
// when appending a newly created queue.
func (r *QueueRepository) NextPosition(workspaceID int, collectionID *int) (int, error) {
	where, args := queueScopeClause(workspaceID, collectionID)
	var maxPosition sql.NullInt64
	if err := r.db.QueryRow(
		"SELECT MAX(position) FROM queues WHERE "+where, args...,
	).Scan(&maxPosition); err != nil {
		return 0, fmt.Errorf("next queue position: %w", err)
	}
	if !maxPosition.Valid {
		return 0, nil
	}
	return int(maxPosition.Int64) + 1, nil
}

// Create inserts a queue with its visibility groups and returns the persisted
// row. Returns ErrDuplicateEntry when a row already exists for the built-in
// key.
func (r *QueueRepository) Create(q *models.Queue, visibleGroupIDs []int) (*models.Queue, error) {
	now := time.Now()
	q.CreatedAt, q.UpdatedAt = now, now
	var id int
	err := database.WithTx(r.db, func(tx database.Tx) error {
		if err := lockQueueCollectionScope(tx, q.WorkspaceID, q.CollectionID); err != nil {
			return err
		}
		var err error
		id, err = insertQueue(tx, q, now)
		if err != nil {
			return err
		}
		return replaceQueueVisibleGroups(tx, id, visibleGroupIDs)
	})
	if err != nil {
		if database.IsUniqueConstraintError(err) {
			return nil, ErrDuplicateEntry
		}
		return nil, fmt.Errorf("create queue: %w", err)
	}
	q.ID = id
	return q, nil
}

func insertQueue(tx database.Tx, q *models.Queue, now time.Time) (int, error) {
	var id int
	err := tx.QueryRow(`
		INSERT INTO queues
			(workspace_id, collection_id, name, ql_query, filter_state, position, created_by,
			 builtin_key, is_hidden, group_id, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id
	`, nullableWorkspaceID(q.WorkspaceID), q.CollectionID, q.Name, q.QLQuery, q.FilterState, q.Position,
		q.CreatedBy, q.BuiltinKey, q.IsHidden, q.GroupID, q.Description, now, now).Scan(&id)
	return id, err
}

// lockQueueCollectionScope serializes queue writes with collection scope
// changes. A stale workspace is rejected after any in-flight move commits; a
// collection with no single workspace locks by id alone.
func lockQueueCollectionScope(tx database.Tx, workspaceID int, collectionID *int) error {
	if collectionID == nil {
		return nil
	}
	if workspaceID <= 0 {
		var currentID int
		err := tx.QueryRow(`
			UPDATE collections SET updated_at = updated_at
			WHERE id = ? RETURNING id
		`, *collectionID).Scan(&currentID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	var currentWorkspace int
	err := tx.QueryRow(`
		UPDATE collections SET updated_at = updated_at
		WHERE id = ? AND workspace_id = ? RETURNING workspace_id
	`, *collectionID, workspaceID).Scan(&currentWorkspace)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// BuiltinOverrideChange lists the persisted settings of a built-in preset to
// change. A nil or unset field keeps its stored value.
type BuiltinOverrideChange struct {
	Hidden           *bool
	GroupSet         bool
	GroupID          *int
	VisibleGroupsSet bool
	VisibleGroupIDs  []int
}

// SaveBuiltinOverride creates or updates the override row of a built-in
// preset while holding the collection scope lock. base carries the scope,
// the catalog name, QL and position used when the row does not exist yet. No
// row is created when the change keeps the preset visible, ungrouped and
// unrestricted, so an untouched preset stays virtual.
func (r *QueueRepository) SaveBuiltinOverride(base *models.Queue, change BuiltinOverrideChange) error {
	if base == nil || base.BuiltinKey == nil {
		return errors.New("built-in queue key is required")
	}
	err := database.WithTx(r.db, func(tx database.Tx) error {
		if err := lockQueueCollectionScope(tx, base.WorkspaceID, base.CollectionID); err != nil {
			return err
		}
		where, args := queueScopeClause(base.WorkspaceID, base.CollectionID)
		var id int
		err := tx.QueryRow("SELECT id FROM queues WHERE "+where+" AND builtin_key = ?",
			append(args, *base.BuiltinKey)...).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			hidden := change.Hidden != nil && *change.Hidden
			grouped := change.GroupSet && change.GroupID != nil
			restricted := change.VisibleGroupsSet && len(change.VisibleGroupIDs) > 0
			if !hidden && !grouped && !restricted {
				return nil
			}
			row := *base
			row.IsHidden = hidden
			if change.GroupSet {
				row.GroupID = change.GroupID
			}
			if id, err = insertQueue(tx, &row, time.Now()); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if err := updateBuiltinOverride(tx, id, change); err != nil {
			return err
		}
		if change.VisibleGroupsSet {
			return replaceQueueVisibleGroups(tx, id, change.VisibleGroupIDs)
		}
		return nil
	})
	if database.IsUniqueConstraintError(err) {
		return ErrDuplicateEntry
	}
	return err
}

func updateBuiltinOverride(tx database.Tx, id int, change BuiltinOverrideChange) error {
	now := time.Now()
	if change.Hidden != nil {
		if _, err := tx.Exec("UPDATE queues SET is_hidden = ?, updated_at = ? WHERE id = ?", *change.Hidden, now, id); err != nil {
			return err
		}
	}
	if change.GroupSet {
		if _, err := tx.Exec("UPDATE queues SET group_id = ?, updated_at = ? WHERE id = ?", change.GroupID, now, id); err != nil {
			return err
		}
	}
	return nil
}

// SetBuiltinHidden persists a built-in queue dismissal or restores the
// preset. Restoring keeps the override row, so the preset's group,
// visibility and position survive a hide and show.
func (r *QueueRepository) SetBuiltinHidden(q *models.Queue, hidden bool) error {
	return r.SaveBuiltinOverride(q, BuiltinOverrideChange{Hidden: &hidden})
}

// Update overwrites the mutable fields of a queue row. A non-nil
// visibleGroupIDs replaces the queue's visibility groups in the same
// transaction; nil keeps them.
func (r *QueueRepository) Update(q *models.Queue, visibleGroupIDs *[]int) error {
	q.UpdatedAt = time.Now()
	err := database.WithTx(r.db, func(tx database.Tx) error {
		if _, err := tx.Exec(`
			UPDATE queues
			SET name = ?, ql_query = ?, filter_state = ?, position = ?, is_hidden = ?,
				group_id = ?, description = ?, updated_at = ?
			WHERE id = ?
		`, q.Name, q.QLQuery, q.FilterState, q.Position, q.IsHidden, q.GroupID, q.Description, q.UpdatedAt, q.ID); err != nil {
			return err
		}
		if visibleGroupIDs == nil {
			return nil
		}
		return replaceQueueVisibleGroups(tx, q.ID, *visibleGroupIDs)
	})
	if err != nil {
		return fmt.Errorf("update queue %d: %w", q.ID, err)
	}
	return nil
}

// Delete removes a queue row by primary key.
func (r *QueueRepository) Delete(id int) error {
	if _, err := r.db.ExecWrite("DELETE FROM queues WHERE id = ?", id); err != nil {
		return fmt.Errorf("delete queue %d: %w", id, err)
	}
	return nil
}

// DeleteByBuiltinKey removes a built-in override or dismissal from the scope,
// restoring the virtual preset.
func (r *QueueRepository) DeleteByBuiltinKey(workspaceID int, collectionID *int, builtinKey string) error {
	where, args := queueScopeClause(workspaceID, collectionID)
	if _, err := r.db.ExecWrite(
		"DELETE FROM queues WHERE "+where+" AND builtin_key = ?", append(args, builtinKey)...,
	); err != nil {
		return fmt.Errorf("delete queue override %q: %w", builtinKey, err)
	}
	return nil
}

// Reorder assigns sequential positions to the given queue ids within the
// scope in one transaction. Ids outside the scope are ignored. Group
// membership is unchanged, so queues keep their relative order inside each
// group.
func (r *QueueRepository) Reorder(workspaceID int, collectionID *int, orderedIDs []int) error {
	where, args := queueScopeClause(workspaceID, collectionID)
	return database.WithTx(r.db, func(tx database.Tx) error {
		now := time.Now()
		for position, id := range orderedIDs {
			if _, err := tx.Exec(
				"UPDATE queues SET position = ?, updated_at = ? WHERE id = ? AND "+where,
				append([]any{position, now, id}, args...)...,
			); err != nil {
				return fmt.Errorf("reorder queue %d: %w", id, err)
			}
		}
		return nil
	})
}

// ListVisibleGroupIDs returns the visibility groups of each given queue, keyed
// by queue id. Queues without restrictions are absent from the map.
func (r *QueueRepository) ListVisibleGroupIDs(queueIDs []int) (map[int][]int, error) {
	result := make(map[int][]int)
	clause, args := inPlaceholders(queueIDs)
	if clause == "" {
		return result, nil
	}
	rows, err := r.db.Query(
		"SELECT queue_id, group_id FROM queue_visible_groups WHERE queue_id IN ("+clause+") ORDER BY queue_id, group_id",
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list queue visibility: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var queueID, groupID int
		if err := rows.Scan(&queueID, &groupID); err != nil {
			return nil, fmt.Errorf("scan queue visibility: %w", err)
		}
		result[queueID] = append(result[queueID], groupID)
	}
	return result, rows.Err()
}

func replaceQueueVisibleGroups(tx database.Tx, queueID int, groupIDs []int) error {
	if _, err := tx.Exec("DELETE FROM queue_visible_groups WHERE queue_id = ?", queueID); err != nil {
		return fmt.Errorf("clear queue visibility: %w", err)
	}
	for _, groupID := range groupIDs {
		if _, err := tx.Exec(
			"INSERT INTO queue_visible_groups (queue_id, group_id) VALUES (?, ?)", queueID, groupID,
		); err != nil {
			return fmt.Errorf("add queue visibility: %w", err)
		}
	}
	return nil
}

// QueuePlacement is one queue's place in a saved panel layout. Custom queues
// carry QueueID. Built-in presets carry Builtin, the row inserted when the
// preset has no override yet; Virtual marks a placement equal to the
// preset's catalog default, which needs no new row.
type QueuePlacement struct {
	QueueID  int
	Builtin  *models.Queue
	Virtual  bool
	GroupID  *int
	Position int
}

// ApplyLayout rewrites the order of the scope's groups and the group and
// position of each placed queue in one transaction. A group or queue outside
// the scope fails the whole layout with ErrNotFound.
func (r *QueueRepository) ApplyLayout(workspaceID int, collectionID *int, groupOrder []int, placements []QueuePlacement) error {
	where, args := queueScopeClause(workspaceID, collectionID)
	return database.WithTx(r.db, func(tx database.Tx) error {
		if err := lockQueueCollectionScope(tx, workspaceID, collectionID); err != nil {
			return err
		}
		now := time.Now()
		for position, groupID := range groupOrder {
			if err := execInScope(tx,
				"UPDATE queue_groups SET position = ?, updated_at = ? WHERE id = ? AND "+where,
				append([]any{position, now, groupID}, args...)); err != nil {
				return err
			}
		}
		for _, placement := range placements {
			if err := applyQueuePlacement(tx, where, args, placement, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func applyQueuePlacement(tx database.Tx, where string, scopeArgs []any, placement QueuePlacement, now time.Time) error {
	queueID := placement.QueueID
	if placement.Builtin != nil {
		err := tx.QueryRow("SELECT id FROM queues WHERE "+where+" AND builtin_key = ?",
			append(append([]any{}, scopeArgs...), *placement.Builtin.BuiltinKey)...).Scan(&queueID)
		if errors.Is(err, sql.ErrNoRows) {
			if placement.Virtual {
				return nil
			}
			row := *placement.Builtin
			row.GroupID = placement.GroupID
			row.Position = placement.Position
			_, err = insertQueue(tx, &row, now)
			return err
		}
		if err != nil {
			return err
		}
	}
	return execInScope(tx,
		"UPDATE queues SET group_id = ?, position = ?, updated_at = ? WHERE id = ? AND "+where,
		append([]any{placement.GroupID, placement.Position, now, queueID}, scopeArgs...))
}

// execInScope runs a scoped single-row UPDATE and reports ErrNotFound when
// the row is not in the scope.
func execInScope(tx database.Tx, query string, args []any) error {
	result, err := tx.Exec(query, args...)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func scanQueue(row rowScanner) (models.Queue, error) {
	var q models.Queue
	var workspaceID, collectionID, createdBy, groupID sql.NullInt64
	var filterState, builtinKey, description sql.NullString
	if err := row.Scan(&q.ID, &workspaceID, &collectionID, &q.Name, &q.QLQuery, &filterState,
		&q.Position, &createdBy, &builtinKey, &q.IsHidden, &groupID, &description,
		&q.CreatedAt, &q.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return q, err
		}
		return q, fmt.Errorf("scan queue: %w", err)
	}
	if workspaceID.Valid {
		q.WorkspaceID = int(workspaceID.Int64)
	}
	q.CollectionID = nullIntPtr(collectionID)
	q.CreatedBy = nullIntPtr(createdBy)
	q.GroupID = nullIntPtr(groupID)
	q.FilterState = nullStringPtr(filterState)
	q.BuiltinKey = nullStringPtr(builtinKey)
	q.Description = nullStringPtr(description)
	return q, nil
}
