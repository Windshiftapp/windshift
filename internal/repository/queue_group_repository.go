package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
)

// QueueGroupRepository persists the groups of the support-queue panel. A
// group shares the scope of the queues it holds: a collection or, when
// collectionID is nil, the workspace default view.
type QueueGroupRepository struct {
	db database.Database
}

// NewQueueGroupRepository creates a queue group repository.
func NewQueueGroupRepository(db database.Database) *QueueGroupRepository {
	return &QueueGroupRepository{db: db}
}

const queueGroupColumns = `id, workspace_id, collection_id, name, description, color,
	position, created_by, created_at, updated_at`

// ListByScope returns the scope's groups ordered by position, id.
func (r *QueueGroupRepository) ListByScope(workspaceID int, collectionID *int) ([]models.QueueGroup, error) {
	where, args := queueScopeClause(workspaceID, collectionID)
	rows, err := r.db.Query(
		"SELECT "+queueGroupColumns+" FROM queue_groups WHERE "+where+" ORDER BY position, id", args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list queue groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	result := []models.QueueGroup{}
	for rows.Next() {
		group, err := scanQueueGroup(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, group)
	}
	return result, rows.Err()
}

// GetByID loads one group. Returns ErrNotFound when missing.
func (r *QueueGroupRepository) GetByID(id int) (*models.QueueGroup, error) {
	group, err := scanQueueGroup(r.db.QueryRow("SELECT "+queueGroupColumns+" FROM queue_groups WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &group, nil
}

// Create appends a group after the last one of its scope and returns the
// persisted row.
func (r *QueueGroupRepository) Create(group *models.QueueGroup) (*models.QueueGroup, error) {
	now := time.Now()
	group.CreatedAt, group.UpdatedAt = now, now
	err := database.WithTx(r.db, func(tx database.Tx) error {
		if err := lockQueueCollectionScope(tx, group.WorkspaceID, group.CollectionID); err != nil {
			return err
		}
		where, args := queueScopeClause(group.WorkspaceID, group.CollectionID)
		var maxPosition sql.NullInt64
		if err := tx.QueryRow("SELECT MAX(position) FROM queue_groups WHERE "+where, args...).Scan(&maxPosition); err != nil {
			return err
		}
		group.Position = 0
		if maxPosition.Valid {
			group.Position = int(maxPosition.Int64) + 1
		}
		return tx.QueryRow(`
			INSERT INTO queue_groups
				(workspace_id, collection_id, name, description, color, position, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id
		`, nullableWorkspaceID(group.WorkspaceID), group.CollectionID, group.Name, group.Description, group.Color,
			group.Position, group.CreatedBy, now, now).Scan(&group.ID)
	})
	if err != nil {
		return nil, fmt.Errorf("create queue group: %w", err)
	}
	return group, nil
}

// Update overwrites the name, description and color of a group.
func (r *QueueGroupRepository) Update(group *models.QueueGroup) error {
	group.UpdatedAt = time.Now()
	if _, err := r.db.ExecWrite(`
		UPDATE queue_groups SET name = ?, description = ?, color = ?, updated_at = ? WHERE id = ?
	`, group.Name, group.Description, group.Color, group.UpdatedAt, group.ID); err != nil {
		return fmt.Errorf("update queue group %d: %w", group.ID, err)
	}
	return nil
}

// Delete removes a group. Its queues stay in the scope, ungrouped; the
// explicit reset keeps that true where foreign keys are not enforced.
func (r *QueueGroupRepository) Delete(id int) error {
	return database.WithTx(r.db, func(tx database.Tx) error {
		if _, err := tx.Exec("UPDATE queues SET group_id = NULL, updated_at = ? WHERE group_id = ?", time.Now(), id); err != nil {
			return fmt.Errorf("ungroup queues of group %d: %w", id, err)
		}
		if _, err := tx.Exec("DELETE FROM queue_groups WHERE id = ?", id); err != nil {
			return fmt.Errorf("delete queue group %d: %w", id, err)
		}
		return nil
	})
}

func scanQueueGroup(row rowScanner) (models.QueueGroup, error) {
	var group models.QueueGroup
	var workspaceID, collectionID, createdBy sql.NullInt64
	var description, color sql.NullString
	if err := row.Scan(&group.ID, &workspaceID, &collectionID, &group.Name, &description, &color,
		&group.Position, &createdBy, &group.CreatedAt, &group.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return group, err
		}
		return group, fmt.Errorf("scan queue group: %w", err)
	}
	if workspaceID.Valid {
		group.WorkspaceID = int(workspaceID.Int64)
	}
	group.CollectionID = nullIntPtr(collectionID)
	group.CreatedBy = nullIntPtr(createdBy)
	group.Description = nullStringPtr(description)
	group.Color = nullStringPtr(color)
	return group, nil
}
