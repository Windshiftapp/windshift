package services

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"windshift/internal/models"
	"windshift/internal/repository"
)

var ErrSavedTimeReportInvalid = errors.New("invalid saved time report")

// SavedTimeReportInput is the create payload for a user-owned report.
type SavedTimeReportInput struct {
	Name              string
	Mode              string
	CustomerID        *int
	CustomerName      string
	ProjectID         *int
	ProjectName       string
	DateFrom          string
	DateTo            string
	DescriptionFilter string
}

// SavedTimeReportService validates and persists saved time report definitions.
type SavedTimeReportService struct {
	repo *repository.SavedTimeReportRepository
}

// NewSavedTimeReportService creates a SavedTimeReportService.
func NewSavedTimeReportService(repo *repository.SavedTimeReportRepository) *SavedTimeReportService {
	return &SavedTimeReportService{repo: repo}
}

// List returns the user's saved reports, newest first.
func (s *SavedTimeReportService) List(userID int) ([]models.SavedTimeReport, error) {
	return s.repo.ListByUser(userID)
}

// Create validates and persists a report for the user.
func (s *SavedTimeReportService) Create(userID int, input SavedTimeReportInput) (*models.SavedTimeReport, error) {
	report := &models.SavedTimeReport{
		UserID:            userID,
		Name:              strings.TrimSpace(input.Name),
		Mode:              input.Mode,
		CustomerID:        input.CustomerID,
		CustomerName:      strings.TrimSpace(input.CustomerName),
		ProjectID:         input.ProjectID,
		ProjectName:       strings.TrimSpace(input.ProjectName),
		DateFrom:          strings.TrimSpace(input.DateFrom),
		DateTo:            strings.TrimSpace(input.DateTo),
		DescriptionFilter: input.DescriptionFilter,
	}
	if err := validateSavedTimeReport(report); err != nil {
		return nil, err
	}
	return s.repo.Create(report)
}

// Delete removes one report owned by the user.
func (s *SavedTimeReportService) Delete(userID, id int) error {
	return s.repo.Delete(userID, id)
}

func validateSavedTimeReport(report *models.SavedTimeReport) error {
	if report.Name == "" {
		return fmt.Errorf("%w: name is required", ErrSavedTimeReportInvalid)
	}
	if utf8.RuneCountInString(report.Name) > 120 {
		return fmt.Errorf("%w: name must be at most 120 characters", ErrSavedTimeReportInvalid)
	}
	switch report.Mode {
	case models.SavedTimeReportModePersonal:
	case models.SavedTimeReportModeProject:
		if report.ProjectID == nil || *report.ProjectID <= 0 {
			return fmt.Errorf("%w: project is required for project reports", ErrSavedTimeReportInvalid)
		}
	default:
		return fmt.Errorf("%w: mode must be personal or project", ErrSavedTimeReportInvalid)
	}
	if report.CustomerID != nil && *report.CustomerID <= 0 {
		return fmt.Errorf("%w: customer is invalid", ErrSavedTimeReportInvalid)
	}
	if report.ProjectID != nil && *report.ProjectID <= 0 {
		return fmt.Errorf("%w: project is invalid", ErrSavedTimeReportInvalid)
	}
	if utf8.RuneCountInString(report.CustomerName) > 200 || utf8.RuneCountInString(report.ProjectName) > 200 {
		return fmt.Errorf("%w: filter labels are too long", ErrSavedTimeReportInvalid)
	}
	if utf8.RuneCountInString(report.DescriptionFilter) > 500 {
		return fmt.Errorf("%w: description filter must be at most 500 characters", ErrSavedTimeReportInvalid)
	}
	from, err := time.Parse(time.DateOnly, report.DateFrom)
	if err != nil {
		return fmt.Errorf("%w: date_from must be YYYY-MM-DD", ErrSavedTimeReportInvalid)
	}
	to, err := time.Parse(time.DateOnly, report.DateTo)
	if err != nil {
		return fmt.Errorf("%w: date_to must be YYYY-MM-DD", ErrSavedTimeReportInvalid)
	}
	if to.Before(from) {
		return fmt.Errorf("%w: date_to must not be before date_from", ErrSavedTimeReportInvalid)
	}
	if to.Sub(from) > time.Duration(MaxWorklogReportRangeDays)*24*time.Hour {
		return fmt.Errorf("%w: date range must be at most %d days", ErrSavedTimeReportInvalid, MaxWorklogReportRangeDays)
	}
	return nil
}
