package jiraimport

import (
	"database/sql"

	"windshift/internal/services"
)

// FindImportedMilestone returns the workspace milestone that an earlier import
// from the same connection created for a Jira version, or nil. A milestone that
// an import only matched by name belongs to the workspace and is not returned.
func (s *Service) FindImportedMilestone(currentJobID, jiraID string, workspaceID int) (*services.MilestoneResult, error) {
	rows, err := s.db.Query(`
		SELECT m.windshift_id, m.metadata_json
		FROM jira_import_id_mappings m
		JOIN jira_import_jobs previous_job ON previous_job.id = m.job_id
		JOIN jira_import_jobs current_job ON current_job.id = ?
		JOIN milestones ms ON ms.id = m.windshift_id
		WHERE m.job_id <> current_job.id
		  AND previous_job.connection_id = current_job.connection_id
		  AND previous_job.status <> 'data_deleted'
		  AND m.entity_type = 'milestone'
		  AND m.jira_id = ?
		  AND ms.workspace_id = ?
		ORDER BY m.id
	`, currentJobID, jiraID, workspaceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	milestoneID := 0
	for rows.Next() {
		var id int
		var metadata sql.NullString
		if err := rows.Scan(&id, &metadata); err != nil {
			return nil, err
		}
		if MappingWasCreated(metadata) {
			milestoneID = id
		}
	}
	if err := rows.Err(); err != nil || milestoneID == 0 {
		return nil, err
	}
	return s.planning.GetMilestone(milestoneID)
}

// RefreshMilestone applies the current state of a Jira version to a milestone
// that an import created. A description or date that Jira does not have is kept,
// and so is the in-progress status, which Jira versions cannot express.
func (s *Service) RefreshMilestone(milestone *services.MilestoneResult, version services.CreateMilestoneParams) error {
	currentDate := jiraDateOnly(milestone.TargetDate)
	description, targetDate, status := version.Description, currentDate, version.Status
	if description == "" {
		description = milestone.Description
	}
	if version.TargetDate != nil {
		targetDate = *version.TargetDate
	}
	if status == "planning" && milestone.Status == "in-progress" {
		status = milestone.Status
	}
	if version.Name == milestone.Name && description == milestone.Description &&
		targetDate == currentDate && status == milestone.Status {
		return nil
	}
	params := services.UpdateMilestoneParams{
		ID:          milestone.ID,
		Name:        version.Name,
		Description: description,
		Status:      status,
		CategoryID:  milestone.CategoryID,
		WorkspaceID: milestone.WorkspaceID,
	}
	if targetDate != "" {
		params.TargetDate = &targetDate
	}
	_, err := s.planning.UpdateMilestone(params)
	return err
}
