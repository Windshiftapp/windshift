package models

// SavedTimeReport is a user-owned report definition for the Time & Projects
// reports screen. Filter labels are display snapshots so the saved list still
// reads correctly after a customer or project is renamed or removed.
type SavedTimeReport struct {
	ID                int    `json:"id"`
	UserID            int    `json:"user_id"`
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

// SavedTimeReport modes mirror the reports screen's personal/project split.
const (
	SavedTimeReportModePersonal = "personal"
	SavedTimeReportModeProject  = "project"
)
