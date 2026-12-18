CREATE TABLE IF NOT EXISTS workspace_alert_rules (
	id SERIAL PRIMARY KEY,
	workspace_id INTEGER NOT NULL,
	team_id INTEGER NOT NULL,
	event_type TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'all' CHECK (scope IN ('all', 'unassigned')),
	created_by INTEGER,
	created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
	FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE,
	FOREIGN KEY (created_by) REFERENCES users(id) ON DELETE SET NULL,
	UNIQUE(workspace_id, team_id, event_type)
);
