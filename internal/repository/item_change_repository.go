package repository

import (
	"database/sql"
	"fmt"
	"strings"

	"windshift/internal/database"
	"windshift/internal/queryauth"
)

// ItemChangeRow is a compact item change-log entry for delta polling.
type ItemChangeRow struct {
	ItemID  int
	Deleted bool
}

// ItemChangeEvent is one ordered item change-log entry.
type ItemChangeEvent struct {
	Cursor     int64
	ItemID     int
	ChangeType string
}

// ItemChangeRepository provides data access for item delta/change-log queries.
type ItemChangeRepository struct {
	db database.Database
}

// NewItemChangeRepository creates an ItemChangeRepository.
func NewItemChangeRepository(db database.Database) *ItemChangeRepository {
	return &ItemChangeRepository{db: db}
}

// CollectionExistsInWorkspace reports whether collectionID exists, and if a
// workspaceID is supplied, whether it belongs to that workspace.
func (r *ItemChangeRepository) CollectionExistsInWorkspace(collectionID, workspaceID int) (bool, error) {
	var collectionWorkspaceID sql.NullInt64
	err := r.db.QueryRow("SELECT workspace_id FROM collections WHERE id = ?", collectionID).Scan(&collectionWorkspaceID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if workspaceID > 0 && collectionWorkspaceID.Valid && int(collectionWorkspaceID.Int64) != workspaceID {
		return false, nil
	}
	return true, nil
}

// CurrentWatermark returns the maximum item_change_log id visible in scope.
func (r *ItemChangeRepository) CurrentWatermark(accessibleWorkspaceIDs []int, workspaceID int) (int64, error) {
	where, args := itemChangeScopeWhere(accessibleWorkspaceIDs, workspaceID, 0)
	var watermark sql.NullInt64
	err := r.db.QueryRow("SELECT COALESCE(MAX(id), 0) FROM item_change_log "+where, args...).Scan(&watermark)
	if err != nil {
		return 0, err
	}
	return watermark.Int64, nil
}

// StableCurrentWatermark returns a watermark that cannot be overtaken by an
// already-started PostgreSQL writer. BIGSERIAL values are allocated before
// commit, so a plain MAX(id) can otherwise observe a later transaction and
// permanently skip an earlier one that commits afterward.
func (r *ItemChangeRepository) StableCurrentWatermark(accessibleWorkspaceIDs []int, workspaceID int) (int64, error) {
	if r.db.GetDriverName() != "postgres" {
		return r.CurrentWatermark(accessibleWorkspaceIDs, workspaceID)
	}

	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("LOCK TABLE item_change_log IN SHARE MODE"); err != nil {
		return 0, err
	}

	where, args := itemChangeScopeWhere(accessibleWorkspaceIDs, workspaceID, 0)
	var watermark sql.NullInt64
	if err := tx.QueryRow("SELECT COALESCE(MAX(id), 0) FROM item_change_log "+where, args...).Scan(&watermark); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return watermark.Int64, nil
}

// QueryPage returns ordered changes in the fixed (after, through] watermark
// window. Callers can page without incorporating changes committed after the
// first page's watermark.
func (r *ItemChangeRepository) QueryPage(accessibleWorkspaceIDs []int, workspaceID int, after, through int64, limit int) ([]ItemChangeEvent, error) {
	where, args := itemChangeScopeWhere(accessibleWorkspaceIDs, workspaceID, after)
	where += " AND id <= ?"
	args = append(args, through, limit)
	rows, err := r.db.Query(`
		SELECT id, item_id, change_type
		FROM item_change_log
		`+where+`
		ORDER BY id ASC
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	changes := []ItemChangeEvent{}
	for rows.Next() {
		var change ItemChangeEvent
		if err := rows.Scan(&change.Cursor, &change.ItemID, &change.ChangeType); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

func itemChangeScopeWhere(accessibleWorkspaceIDs []int, workspaceID int, since int64) (where string, args []any) {
	clauses := []string{}
	if since > 0 {
		clauses = append(clauses, "id > ?")
		args = append(args, since)
	}
	if workspaceID > 0 {
		clauses = append(clauses, "workspace_id = ?")
		args = append(args, workspaceID)
	} else {
		placeholders := strings.TrimRight(strings.Repeat("?,", len(accessibleWorkspaceIDs)), ",")
		clauses = append(clauses, "workspace_id IN ("+placeholders+")")
		for _, id := range accessibleWorkspaceIDs {
			args = append(args, id)
		}
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

// CurrentWatermarkPolicy resolves the visible watermark with the effective
// workspace-policy relation instead of a bound full workspace id list.
func (r *ItemChangeRepository) CurrentWatermarkPolicy(policy *queryauth.WorkspacePolicy, workspaceID int) (int64, error) {
	where, args, defs, policyArgs, err := r.policyChangeScope(policy, workspaceID, 0)
	if err != nil {
		return 0, err
	}
	query := withPolicyCTE(defs, "SELECT COALESCE(MAX(id), 0) FROM item_change_log "+where)
	args = prependPolicyCTEArgs(policyArgs, args)
	var watermark sql.NullInt64
	if err := r.db.QueryRow(query, args...).Scan(&watermark); err != nil {
		return 0, err
	}
	return watermark.Int64, nil
}

// StableCurrentWatermarkPolicy is the policy-scoped PostgreSQL-safe watermark.
func (r *ItemChangeRepository) StableCurrentWatermarkPolicy(policy *queryauth.WorkspacePolicy, workspaceID int) (int64, error) {
	if r.db.GetDriverName() != "postgres" {
		return r.CurrentWatermarkPolicy(policy, workspaceID)
	}
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("LOCK TABLE item_change_log IN SHARE MODE"); err != nil {
		return 0, err
	}
	where, args, defs, policyArgs, err := r.policyChangeScope(policy, workspaceID, 0)
	if err != nil {
		return 0, err
	}
	query := withPolicyCTE(defs, "SELECT COALESCE(MAX(id), 0) FROM item_change_log "+where)
	args = prependPolicyCTEArgs(policyArgs, args)
	var watermark sql.NullInt64
	if err := tx.QueryRow(query, args...).Scan(&watermark); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return watermark.Int64, nil
}

// QueryPagePolicy pages the fixed change window under the effective policy.
func (r *ItemChangeRepository) QueryPagePolicy(policy *queryauth.WorkspacePolicy, workspaceID int, after, through int64, limit int) ([]ItemChangeEvent, error) {
	where, args, defs, policyArgs, err := r.policyChangeScope(policy, workspaceID, after)
	if err != nil {
		return nil, err
	}
	where += " AND id <= ?"
	args = append(args, through, limit)
	query := withPolicyCTE(defs, "SELECT id, item_id, change_type FROM item_change_log "+where+" ORDER BY id ASC LIMIT ?")
	args = prependPolicyCTEArgs(policyArgs, args)
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := []ItemChangeEvent{}
	for rows.Next() {
		var change ItemChangeEvent
		if err := rows.Scan(&change.Cursor, &change.ItemID, &change.ChangeType); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

func (r *ItemChangeRepository) policyChangeScope(policy *queryauth.WorkspacePolicy, workspaceID int, since int64) (where string, args []any, defs string, policyArgs []any, err error) {
	clauses := []string{}
	if since > 0 {
		clauses = append(clauses, "id > ?")
		args = append(args, since)
	}
	if workspaceID > 0 {
		clauses = append(clauses, "workspace_id = ?")
		args = append(args, workspaceID)
	}
	if policy != nil {
		if policy.Empty() {
			clauses = append(clauses, "1 = 0")
		} else {
			clauses = append(clauses, "workspace_id IN (SELECT id FROM "+queryauth.WorkspacesRelation().Name()+")")
			defs, policyArgs = policyCTEDefs(policy, nil, r.db.GetDriverName())
		}
	} else if workspaceID <= 0 {
		return "", nil, "", nil, fmt.Errorf("change scope requires a workspace or policy")
	}
	return "WHERE " + strings.Join(clauses, " AND "), args, defs, policyArgs, nil
}
