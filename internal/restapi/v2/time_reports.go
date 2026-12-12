package v2

import (
	"errors"
	"net/http"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
)

func registerSavedTimeReportRoutes(builder *routeBuilder, reports savedTimeReportApplication) {
	builder.Read("/time/reports", AuthAuthenticated, []string{"time:read"}, listSavedTimeReports(reports))
	builder.JSON(http.MethodPost, "/time/reports", http.StatusCreated, false, AuthAuthenticated, []string{"time:write"}, createSavedTimeReport(reports))
	builder.Command(http.MethodDelete, "/time/reports/{report_id}", AuthAuthenticated, []string{"time:write"}, deleteSavedTimeReport(reports))
}

type savedTimeReportDTO struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	Mode              string `json:"mode"`
	CustomerID        *int   `json:"customer_id"`
	CustomerName      string `json:"customer_name"`
	ProjectID         *int   `json:"project_id"`
	ProjectName       string `json:"project_name"`
	DateFrom          string `json:"date_from"`
	DateTo            string `json:"date_to"`
	DescriptionFilter string `json:"description_filter"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`
}

type savedTimeReportCreateRequest struct {
	Name              string `json:"name"`
	Mode              string `json:"mode"`
	CustomerID        *int   `json:"customer_id"`
	CustomerName      string `json:"customer_name"`
	ProjectID         *int   `json:"project_id"`
	ProjectName       string `json:"project_name"`
	DateFrom          string `json:"date_from"`
	DateTo            string `json:"date_to"`
	DescriptionFilter string `json:"description_filter"`
}

func listSavedTimeReports(reports savedTimeReportApplication) readOperation[[]savedTimeReportDTO] {
	return func(r *http.Request) ([]savedTimeReportDTO, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		saved, err := reports.List(user.ID)
		if err != nil {
			return nil, internalError(err)
		}
		result := make([]savedTimeReportDTO, 0, len(saved))
		for _, report := range saved {
			result = append(result, savedTimeReportFromModel(report))
		}
		return result, nil
	}
}

func createSavedTimeReport(reports savedTimeReportApplication) jsonOperation[savedTimeReportCreateRequest, savedTimeReportDTO] {
	return func(r *http.Request, input savedTimeReportCreateRequest) (savedTimeReportDTO, error) {
		user, err := principal(r)
		if err != nil {
			return savedTimeReportDTO{}, err
		}
		saved, err := reports.Create(user.ID, services.SavedTimeReportInput{
			Name:              input.Name,
			Mode:              input.Mode,
			CustomerID:        input.CustomerID,
			CustomerName:      input.CustomerName,
			ProjectID:         input.ProjectID,
			ProjectName:       input.ProjectName,
			DateFrom:          input.DateFrom,
			DateTo:            input.DateTo,
			DescriptionFilter: input.DescriptionFilter,
		})
		if err != nil {
			if errors.Is(err, services.ErrSavedTimeReportInvalid) {
				return savedTimeReportDTO{}, newError(http.StatusBadRequest, "invalid_request", err.Error())
			}
			return savedTimeReportDTO{}, internalError(err)
		}
		return savedTimeReportFromModel(*saved), nil
	}
}

func deleteSavedTimeReport(reports savedTimeReportApplication) commandOperation {
	return func(r *http.Request) error {
		user, err := principal(r)
		if err != nil {
			return err
		}
		id, err := pathID(r, "report_id")
		if err != nil {
			return err
		}
		if err := reports.Delete(user.ID, id); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return newError(http.StatusNotFound, "not_found", "Saved report was not found")
			}
			return internalError(err)
		}
		return nil
	}
}

func savedTimeReportFromModel(report models.SavedTimeReport) savedTimeReportDTO {
	return savedTimeReportDTO{
		ID:                report.ID,
		Name:              report.Name,
		Mode:              report.Mode,
		CustomerID:        report.CustomerID,
		CustomerName:      report.CustomerName,
		ProjectID:         report.ProjectID,
		ProjectName:       report.ProjectName,
		DateFrom:          report.DateFrom,
		DateTo:            report.DateTo,
		DescriptionFilter: report.DescriptionFilter,
		CreatedAt:         report.CreatedAt,
		UpdatedAt:         report.UpdatedAt,
	}
}
