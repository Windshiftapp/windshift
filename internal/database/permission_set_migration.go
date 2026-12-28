package database

// These are the administrator's template records. They never populate
// role_permissions, workspace membership or global grants.
const permissionSetAssignments = permissionSetRoles + permissionSetGroups + permissionSetUsers

const permissionSetRoles = `
CREATE TABLE IF NOT EXISTS permission_set_role_assignments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	permission_set_id INTEGER NOT NULL REFERENCES permission_sets(id) ON DELETE CASCADE,
	permission_id INTEGER NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
	role_id INTEGER NOT NULL REFERENCES workspace_roles(id) ON DELETE CASCADE,
	created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(permission_set_id, permission_id, role_id)
);`

const permissionSetGroups = `
CREATE TABLE IF NOT EXISTS permission_set_group_assignments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	permission_set_id INTEGER NOT NULL REFERENCES permission_sets(id) ON DELETE CASCADE,
	permission_id INTEGER NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
	group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
	created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(permission_set_id, permission_id, group_id)
);`

const permissionSetUsers = `
CREATE TABLE IF NOT EXISTS permission_set_user_assignments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	permission_set_id INTEGER NOT NULL REFERENCES permission_sets(id) ON DELETE CASCADE,
	permission_id INTEGER NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(permission_set_id, permission_id, user_id)
);
`
