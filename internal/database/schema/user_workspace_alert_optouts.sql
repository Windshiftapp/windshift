-- Users listed here are skipped by the workspace alert rules of that workspace.

CREATE TABLE IF NOT EXISTS user_workspace_alert_optouts (
	user_id INTEGER NOT NULL,
	workspace_id INTEGER NOT NULL,
	created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (user_id, workspace_id),
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_user_workspace_alert_optouts_workspace ON user_workspace_alert_optouts(workspace_id);
