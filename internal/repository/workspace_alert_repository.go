package repository

import (
	"context"
	"database/sql"
	"fmt"

	"windshift/internal/database"
	"windshift/internal/models"
)

// WorkspaceAlertRepository owns workspace_alert_rules and
// user_workspace_alert_optouts.
type WorkspaceAlertRepository struct {
	db database.Database
}

// NewWorkspaceAlertRepository constructs the repository.
func NewWorkspaceAlertRepository(db database.Database) *WorkspaceAlertRepository {
	return &WorkspaceAlertRepository{db: db}
}

const workspaceAlertRuleSelect = `SELECT r.id, r.workspace_id, r.team_id, r.event_type, r.scope, r.created_by, r.created_at, r.updated_at, t.name
	FROM workspace_alert_rules r
	JOIN teams t ON t.id = r.team_id`

// List returns every alert rule of a workspace.
func (r *WorkspaceAlertRepository) List(ctx context.Context, workspaceID int) ([]models.WorkspaceAlertRule, error) {
	return r.query(ctx, workspaceAlertRuleSelect+` WHERE r.workspace_id = ? ORDER BY r.id`, workspaceID)
}

// ListBoundForEvent returns the rules for an event whose team is still bound
// to the workspace.
func (r *WorkspaceAlertRepository) ListBoundForEvent(ctx context.Context, workspaceID int, eventType string) ([]models.WorkspaceAlertRule, error) {
	return r.query(ctx, workspaceAlertRuleSelect+`
		JOIN team_workspace_bindings b ON b.team_id = r.team_id AND b.workspace_id = r.workspace_id
		WHERE r.workspace_id = ? AND r.event_type = ? ORDER BY r.id`, workspaceID, eventType)
}

// Get returns one alert rule scoped to its workspace.
func (r *WorkspaceAlertRepository) Get(ctx context.Context, workspaceID, ruleID int) (*models.WorkspaceAlertRule, error) {
	rules, err := r.query(ctx, workspaceAlertRuleSelect+` WHERE r.id = ? AND r.workspace_id = ?`, ruleID, workspaceID)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return nil, ErrNotFound
	}
	return &rules[0], nil
}

// Create inserts an alert rule and returns its id.
func (r *WorkspaceAlertRepository) Create(ctx context.Context, rule *models.WorkspaceAlertRule) (int, error) {
	var id int
	err := r.db.QueryRowWriteContext(ctx, `INSERT INTO workspace_alert_rules (workspace_id, team_id, event_type, scope, created_by)
		VALUES (?, ?, ?, ?, ?) RETURNING id`,
		rule.WorkspaceID, rule.TeamID, rule.EventType, rule.Scope, nullableInt(rule.CreatedBy)).Scan(&id)
	if database.IsUniqueConstraintError(err) {
		return 0, ErrDuplicateEntry
	}
	if err != nil {
		return 0, fmt.Errorf("create workspace alert rule: %w", err)
	}
	return id, nil
}

// Update replaces the team, event type and scope of an alert rule.
func (r *WorkspaceAlertRepository) Update(ctx context.Context, rule *models.WorkspaceAlertRule) error {
	result, err := r.db.ExecWriteContext(ctx, `UPDATE workspace_alert_rules
		SET team_id = ?, event_type = ?, scope = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND workspace_id = ?`,
		rule.TeamID, rule.EventType, rule.Scope, rule.ID, rule.WorkspaceID)
	if database.IsUniqueConstraintError(err) {
		return ErrDuplicateEntry
	}
	if err != nil {
		return fmt.Errorf("update workspace alert rule: %w", err)
	}
	return requireAffected(result)
}

// Delete removes an alert rule scoped to its workspace.
func (r *WorkspaceAlertRepository) Delete(ctx context.Context, workspaceID, ruleID int) error {
	result, err := r.db.ExecWriteContext(ctx, `DELETE FROM workspace_alert_rules WHERE id = ? AND workspace_id = ?`, ruleID, workspaceID)
	if err != nil {
		return fmt.Errorf("delete workspace alert rule: %w", err)
	}
	return requireAffected(result)
}

// ListSubscriptions returns the workspaces whose bound alert rules target a
// team the user belongs to directly or through a group.
func (r *WorkspaceAlertRepository) ListSubscriptions(ctx context.Context, userID int) ([]models.WorkspaceAlertSubscription, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT w.id, w.name, o.user_id IS NOT NULL
		FROM workspace_alert_rules r
		JOIN team_workspace_bindings b ON b.team_id = r.team_id AND b.workspace_id = r.workspace_id
		JOIN workspaces w ON w.id = r.workspace_id
		LEFT JOIN user_workspace_alert_optouts o ON o.workspace_id = w.id AND o.user_id = ?
		WHERE r.team_id IN (
			SELECT team_id FROM team_members WHERE user_id = ?
			UNION
			SELECT tg.team_id FROM team_groups tg JOIN group_members gm ON gm.group_id = tg.group_id WHERE gm.user_id = ?
		)
		ORDER BY w.name, w.id`, userID, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("list workspace alert subscriptions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var subscriptions []models.WorkspaceAlertSubscription
	for rows.Next() {
		var subscription models.WorkspaceAlertSubscription
		if err := rows.Scan(&subscription.WorkspaceID, &subscription.WorkspaceName, &subscription.Muted); err != nil {
			return nil, fmt.Errorf("scan workspace alert subscription: %w", err)
		}
		subscriptions = append(subscriptions, subscription)
	}
	return subscriptions, rows.Err()
}

// SetMuted stores or clears a user's opt-out for one workspace.
func (r *WorkspaceAlertRepository) SetMuted(ctx context.Context, userID, workspaceID int, muted bool) error {
	query := `DELETE FROM user_workspace_alert_optouts WHERE user_id = ? AND workspace_id = ?`
	if muted {
		query = `INSERT INTO user_workspace_alert_optouts (user_id, workspace_id) VALUES (?, ?)
			ON CONFLICT (user_id, workspace_id) DO NOTHING`
	}
	if _, err := r.db.ExecWriteContext(ctx, query, userID, workspaceID); err != nil {
		return fmt.Errorf("set workspace alert opt-out: %w", err)
	}
	return nil
}

// MutedUsers returns the users who opted out of a workspace's alerts.
func (r *WorkspaceAlertRepository) MutedUsers(ctx context.Context, workspaceID int) (map[int]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT user_id FROM user_workspace_alert_optouts WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list workspace alert opt-outs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	muted := map[int]bool{}
	for rows.Next() {
		var userID int
		if err := rows.Scan(&userID); err != nil {
			return nil, fmt.Errorf("scan workspace alert opt-out: %w", err)
		}
		muted[userID] = true
	}
	return muted, rows.Err()
}

func (r *WorkspaceAlertRepository) query(ctx context.Context, query string, args ...any) ([]models.WorkspaceAlertRule, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list workspace alert rules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var rules []models.WorkspaceAlertRule
	for rows.Next() {
		var rule models.WorkspaceAlertRule
		var createdBy sql.NullInt64
		if err := rows.Scan(&rule.ID, &rule.WorkspaceID, &rule.TeamID, &rule.EventType, &rule.Scope, &createdBy,
			&rule.CreatedAt, &rule.UpdatedAt, &rule.TeamName); err != nil {
			return nil, fmt.Errorf("scan workspace alert rule: %w", err)
		}
		if createdBy.Valid {
			value := int(createdBy.Int64)
			rule.CreatedBy = &value
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}
