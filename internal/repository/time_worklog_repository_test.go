package repository

import (
	"path/filepath"
	"testing"

	"windshift/internal/database"
)

// newTimeWorklogTestDB builds an isolated SQLite database with the schema,
// migrations and default data (including the no_customer placeholder) applied.
func newTimeWorklogTestDB(t *testing.T) database.Database {
	t.Helper()
	db, err := database.NewSQLiteDBWithPoolSizes(filepath.Join(t.TempDir(), "windshift.db"), 1, 1)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatalf("initialize schema: %v", err)
	}
	return db
}

func seedWorklogTestUser(t *testing.T, db database.Database) int {
	t.Helper()
	var id int
	if err := db.QueryRowWrite(
		`INSERT INTO users (email, username, first_name, last_name) VALUES (?, ?, ?, ?) RETURNING id`,
		"charlie@example.com", "charlie", "Charlie", "Test",
	).Scan(&id); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

// seedNullCustomerProject inserts a time project whose customer_id is NULL,
// reproducing a project written by a path that bypassed the no-customer
// default after the backfill migration already ran at startup.
func seedNullCustomerProject(t *testing.T, db database.Database, name string) int {
	t.Helper()
	var id int
	if err := db.QueryRowWrite(
		`INSERT INTO time_projects (customer_id, name, status) VALUES (NULL, ?, 'Active') RETURNING id`,
		name,
	).Scan(&id); err != nil {
		t.Fatalf("seed NULL-customer project: %v", err)
	}
	return id
}

func countNullCustomerProjects(t *testing.T, db database.Database) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM time_projects WHERE customer_id IS NULL`).Scan(&n); err != nil {
		t.Fatalf("count NULL-customer projects: %v", err)
	}
	return n
}

// TestTimeWorklogReadsNullCustomerProject is the MA-30 regression. On pre-fix
// code the worklog reads INNER JOIN customer_organisations, so a NULL-customer
// project disappears and CreateDetail fails while reading back the row it just
// inserted ("read created worklog: sql: no rows in result set"). After the
// LEFT JOIN + COALESCE fix the worklog is readable with customer_id 0 and an
// empty customer name.
func TestTimeWorklogReadsNullCustomerProject(t *testing.T) {
	db := newTimeWorklogTestDB(t)
	repo := NewTimeWorklogRepository(db)
	userID := seedWorklogTestUser(t, db)
	projectID := seedNullCustomerProject(t, db, "Unassigned project")

	worklog, err := repo.CreateDetail(NewWorklog{
		ProjectID:       projectID,
		UserID:          userID,
		Description:     "Booked against a NULL-customer project",
		DateUnix:        1765000000,
		StartTimeUnix:   1765000000,
		EndTimeUnix:     1765003600,
		DurationMinutes: 60,
	})
	if err != nil {
		t.Fatalf("CreateDetail on NULL-customer project: %v", err)
	}
	if worklog == nil {
		t.Fatal("CreateDetail returned a nil worklog")
	}
	if worklog.CustomerID != 0 {
		t.Fatalf("customer_id = %d, want 0 for a NULL-customer project", worklog.CustomerID)
	}
	if worklog.CustomerName != "" {
		t.Fatalf("customer_name = %q, want empty for a NULL-customer project", worklog.CustomerName)
	}

	rows, total, err := repo.ListForUser(WorklogListFilter{UserID: userID, Limit: 50})
	if err != nil {
		t.Fatalf("ListForUser: %v", err)
	}
	if total < 1 || len(rows) < 1 {
		t.Fatalf("ListForUser total=%d rows=%d, want the NULL-customer worklog to be readable", total, len(rows))
	}
	found := false
	for _, w := range rows {
		if w.ProjectID == projectID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("ListForUser did not return the worklog for project %d", projectID)
	}
}

// TestTimeWorklogBackfillMigrationRestoresNullCustomer exercises the shipped
// 20261117_time_project_customer_backfill migration: it backfills a NULL
// customer to the no_customer placeholder, is idempotent, and its inverse
// restores the seeded pre-state on this isolated copy without losing the row.
func TestTimeWorklogBackfillMigrationRestoresNullCustomer(t *testing.T) {
	db := newTimeWorklogTestDB(t)

	var backfill string
	for _, m := range database.Catalog {
		if m.Version == "20261117_time_project_customer_backfill" {
			backfill = m.SQLite
			break
		}
	}
	if backfill == "" {
		t.Fatal("backfill migration 20261117_time_project_customer_backfill not found in catalog")
	}

	projectID := seedNullCustomerProject(t, db, "Legacy project")
	if got := countNullCustomerProjects(t, db); got != 1 {
		t.Fatalf("seeded NULL-customer projects = %d, want 1", got)
	}

	// Up: backfill NULL -> no_customer.
	if _, err := db.ExecWrite(backfill); err != nil {
		t.Fatalf("run backfill migration: %v", err)
	}
	if got := countNullCustomerProjects(t, db); got != 0 {
		t.Fatalf("after backfill, NULL-customer projects = %d, want 0", got)
	}

	// Idempotent: running it again changes nothing and keeps the invariant.
	if _, err := db.ExecWrite(backfill); err != nil {
		t.Fatalf("re-run backfill migration: %v", err)
	}
	if got := countNullCustomerProjects(t, db); got != 0 {
		t.Fatalf("after second backfill, NULL-customer projects = %d, want 0", got)
	}

	// Down (isolated copy): the migration is a pure data backfill, so the
	// inverse restores the seeded pre-state without dropping the row.
	if _, err := db.ExecWrite(`UPDATE time_projects SET customer_id = NULL WHERE id = ?`, projectID); err != nil {
		t.Fatalf("reverse backfill: %v", err)
	}
	if got := countNullCustomerProjects(t, db); got != 1 {
		t.Fatalf("after reverse, NULL-customer projects = %d, want 1", got)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM time_projects WHERE id = ?`, projectID).Scan(&name); err != nil {
		t.Fatalf("read project after reverse: %v", err)
	}
	if name != "Legacy project" {
		t.Fatalf("project name after reverse = %q, want %q (no data loss)", name, "Legacy project")
	}

	// Re-apply and confirm the backfilled project now reads as "No customer"
	// through the worklog read path added by this fix.
	if _, err := db.ExecWrite(backfill); err != nil {
		t.Fatalf("re-apply backfill migration: %v", err)
	}
	userID := seedWorklogTestUser(t, db)
	worklog, err := NewTimeWorklogRepository(db).CreateDetail(NewWorklog{
		ProjectID:       projectID,
		UserID:          userID,
		Description:     "Booked after backfill",
		DateUnix:        1765000000,
		StartTimeUnix:   1765000000,
		EndTimeUnix:     1765003600,
		DurationMinutes: 60,
	})
	if err != nil {
		t.Fatalf("CreateDetail after backfill: %v", err)
	}
	if worklog.CustomerName != "No customer" {
		t.Fatalf("customer_name after backfill = %q, want %q", worklog.CustomerName, "No customer")
	}
	if worklog.CustomerID == 0 {
		t.Fatal("customer_id after backfill = 0, want the no_customer organisation id")
	}
}
