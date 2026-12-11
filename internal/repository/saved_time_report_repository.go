package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
)

// SavedTimeReportRepository persists per-user saved time report definitions.
// Rows are always read and written by user id, so one user can never address
// another user's report through an id alone.
type SavedTimeReportRepository struct {
	db database.Database
}

// NewSavedTimeReportRepository creates a SavedTimeReportRepository.
func NewSavedTimeReportRepository(db database.Database) *SavedTimeReportRepository {
	return &SavedTimeReportRepository{db: db}
}

const savedTimeReportColumns = `id, user_id, name, mode, customer_id, customer_name,
	project_id, project_name, date_from, date_to, description_filter,
	created_at, updated_at`

// ListByUser returns a user's saved reports, newest first.
func (r *SavedTimeReportRepository) ListByUser(userID int) ([]models.SavedTimeReport, error) {
	rows, err := r.db.Query(
		"SELECT "+savedTimeReportColumns+" FROM saved_time_reports WHERE user_id = ? ORDER BY created_at DESC, id DESC",
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list saved time reports for user %d: %w", userID, err)
	}
	defer func() { _ = rows.Close() }()

	reports := []models.SavedTimeReport{}
	for rows.Next() {
		report, err := scanSavedTimeReport(rows)
		if err != nil {
			return nil, fmt.Errorf("scan saved time report: %w", err)
		}
		reports = append(reports, report)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate saved time reports: %w", err)
	}
	return reports, nil
}

// Create inserts a saved report and returns the persisted row.
func (r *SavedTimeReportRepository) Create(report *models.SavedTimeReport) (*models.SavedTimeReport, error) {
	if report.CreatedAt == 0 {
		report.CreatedAt = time.Now().Unix()
	}
	report.UpdatedAt = report.CreatedAt

	var id int
	err := r.db.QueryRowWrite(`
		INSERT INTO saved_time_reports
			(user_id, name, mode, customer_id, customer_name, project_id, project_name,
			 date_from, date_to, description_filter, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id
	`, report.UserID, report.Name, report.Mode, report.CustomerID, report.CustomerName,
		report.ProjectID, report.ProjectName, report.DateFrom, report.DateTo,
		report.DescriptionFilter, report.CreatedAt, report.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("create saved time report: %w", err)
	}
	report.ID = id
	return report, nil
}

// Delete removes one report owned by the user. ErrNotFound means the row does
// not exist or belongs to someone else.
func (r *SavedTimeReportRepository) Delete(userID, id int) error {
	result, err := r.db.ExecWrite("DELETE FROM saved_time_reports WHERE id = ? AND user_id = ?", id, userID)
	if err != nil {
		return fmt.Errorf("delete saved time report %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete saved time report %d: %w", id, err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

type savedTimeReportScanner interface {
	Scan(...any) error
}

func scanSavedTimeReport(scanner savedTimeReportScanner) (models.SavedTimeReport, error) {
	var report models.SavedTimeReport
	var customerID, projectID sql.NullInt64
	err := scanner.Scan(
		&report.ID, &report.UserID, &report.Name, &report.Mode,
		&customerID, &report.CustomerName, &projectID, &report.ProjectName,
		&report.DateFrom, &report.DateTo, &report.DescriptionFilter,
		&report.CreatedAt, &report.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return report, ErrNotFound
		}
		return report, err
	}
	if customerID.Valid {
		id := int(customerID.Int64)
		report.CustomerID = &id
	}
	if projectID.Valid {
		id := int(projectID.Int64)
		report.ProjectID = &id
	}
	return report, nil
}
