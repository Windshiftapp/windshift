package repository

import (
	"context"
	"database/sql"
	"fmt"
)

// ProgressItemRow is the narrow projection used by planning progress reports.
// It carries only the columns those reports render, so item descriptions,
// custom-field JSON, calendar data, and the status-transition subquery are
// never fetched.
type ProgressItemRow struct {
	ID                  int
	Title               string
	WorkspaceID         int
	WorkspaceKey        string
	WorkspaceItemNumber int
	ItemTypeName        string
	ItemTypeIcon        string
	ItemTypeColor       string
	IterationID         *int
	StatusID            *int
	StatusName          sql.NullString
	StatusBuiltinKey    string
	CategoryName        sql.NullString
	CategoryBuiltinKey  string
	CategoryColor       string
	IsCompleted         sql.NullBool
	PriorityName        sql.NullString
	PriorityBuiltinKey  string
	PriorityColor       string
	AssigneeName        sql.NullString
	AssigneeAvatar      sql.NullString
}

// ListProgressItems returns one keyset page of progress-report rows ordered by
// workspace item number then id. afterNumber/afterID resume after the last row
// of the previous page (0/0 starts at the beginning). It performs no count and
// no OFFSET, so deep pages do not rescan earlier rows. The boolean reports
// whether another page may exist.
func (r *ItemRepository) ListProgressItems(ctx context.Context, params ItemListParams, afterNumber, afterID, limit int) ([]ProgressItemRow, bool, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	whereClause, whereArgs := r.buildWhereClause(params)
	cursor := ""
	if afterNumber > 0 || afterID > 0 {
		cursor = " AND (i.workspace_item_number > ? OR (i.workspace_item_number = ? AND i.id > ?))"
		whereArgs = append(whereArgs, afterNumber, afterNumber, afterID)
	}
	// Fetch one sentinel row so the caller can tell whether a further page
	// exists without issuing a separate count.
	fetch := limit + 1
	query := "WITH page_items AS (SELECT i.id, i.workspace_item_number FROM items i" +
		ItemListFilterJoins() + whereClause + cursor +
		" ORDER BY i.workspace_item_number ASC, i.id ASC LIMIT ?) " +
		`SELECT i.id, i.title, i.workspace_id, w.key, i.workspace_item_number,
		        COALESCE(it.name, ''), COALESCE(it.icon, ''), COALESCE(it.color, ''),
		        i.iteration_id, i.status_id, st.name, COALESCE(st.builtin_key, ''),
		        sc.name, COALESCE(sc.builtin_key, ''), COALESCE(sc.color, ''), sc.is_completed,
		        pri.name, COALESCE(pri.builtin_key, ''), COALESCE(pri.color, ''),
		        assignee.first_name || ' ' || assignee.last_name, assignee.avatar_url
		 FROM items i
		 JOIN workspaces w ON i.workspace_id = w.id
		 LEFT JOIN item_types it ON i.item_type_id = it.id
		 LEFT JOIN statuses st ON i.status_id = st.id
		 LEFT JOIN status_categories sc ON st.category_id = sc.id
		 LEFT JOIN priorities pri ON i.priority_id = pri.id
		 LEFT JOIN users assignee ON i.assignee_id = assignee.id
		 JOIN page_items page ON page.id = i.id
		 ORDER BY i.workspace_item_number ASC, i.id ASC`
	policyDefs, policyArgs := policyCTEDefs(params.Policy, nil, r.db.GetDriverName())
	query = withPolicyCTE(policyDefs, query)
	args := append(prependPolicyCTEArgs(policyArgs, whereArgs), fetch)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("query progress items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]ProgressItemRow, 0, limit)
	for rows.Next() {
		var row ProgressItemRow
		if err := rows.Scan(
			&row.ID, &row.Title, &row.WorkspaceID, &row.WorkspaceKey, &row.WorkspaceItemNumber,
			&row.ItemTypeName, &row.ItemTypeIcon, &row.ItemTypeColor,
			&row.IterationID, &row.StatusID, &row.StatusName, &row.StatusBuiltinKey,
			&row.CategoryName, &row.CategoryBuiltinKey, &row.CategoryColor, &row.IsCompleted,
			&row.PriorityName, &row.PriorityBuiltinKey, &row.PriorityColor,
			&row.AssigneeName, &row.AssigneeAvatar,
		); err != nil {
			return nil, false, fmt.Errorf("scan progress item: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate progress items: %w", err)
	}

	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, nil
}

// CountMilestoneItems counts the items ListProgressItems returns for a milestone
// and how many of them are in a completed status category. It starts from the
// milestone's item links, so SQLite does not walk every item in workspaceIDs.
func (r *ItemRepository) CountMilestoneItems(ctx context.Context, milestoneID int, workspaceIDs []int) (total, completed int, err error) {
	whereClause, args := r.buildWhereClause(ItemListParams{WorkspaceIDs: workspaceIDs})
	query := "SELECT COUNT(*), COALESCE(SUM(CASE WHEN COALESCE(sc.is_completed, FALSE) = TRUE THEN 1 ELSE 0 END), 0) " +
		ItemListFilterFromClause() +
		" JOIN item_milestones im ON im.item_id = i.id AND im.milestone_id = ? " + whereClause
	if err := r.db.QueryRowContext(ctx, query, append([]any{milestoneID}, args...)...).Scan(&total, &completed); err != nil {
		return 0, 0, fmt.Errorf("count milestone items: %w", err)
	}
	return total, completed, nil
}
