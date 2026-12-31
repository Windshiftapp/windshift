package scm

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sanitize"
	"windshift/internal/services"
	"windshift/internal/validation"
)

type issueSyncMappings struct {
	statuses               map[string]int
	reverse                map[string]string
	assignees              map[string]int
	milestones             map[string]int
	labels                 []models.LabelMapping
	filters                []string
	itemTypeRules          []models.IssueSyncItemTypeRule
	itemTypeStatusMappings map[int]models.IssueSyncItemTypeStatusMapping
}

func invalidSyncField(field, message string) error {
	return &validation.ValidationError{Field: field, Message: message}
}

func validIssueState(state string) bool {
	return state == "open" || state == "closed"
}

func mappingKeyID(key string) int {
	id, err := strconv.Atoi(key)
	if err != nil || id <= 0 || strconv.Itoa(id) != key {
		return 0
	}
	return id
}

func (m *issueSyncMappings) decode(req models.IssueSyncConfigRequest) error {
	for _, field := range []struct {
		name, raw string
		target    any
	}{
		{"status_mapping", req.StatusMapping, &m.statuses},
		{"reverse_status_mapping", req.ReverseStatusMapping, &m.reverse},
		{"assignee_mappings", req.AssigneeMappings, &m.assignees},
		{"milestone_mappings", req.MilestoneMappings, &m.milestones},
		{"label_mappings", req.LabelMappings, &m.labels},
		{"filter_labels", req.FilterLabels, &m.filters},
		{"item_type_rules", req.ItemTypeRules, &m.itemTypeRules},
		{"item_type_status_mappings", req.ItemTypeStatusMappings, &m.itemTypeStatusMappings},
	} {
		if len(field.raw) > sanitize.LongTextMaxBytes {
			return invalidSyncField(field.name, "exceeds the maximum size")
		}
		decoder := json.NewDecoder(strings.NewReader(field.raw))
		decoder.DisallowUnknownFields()
		if strings.TrimSpace(field.raw) == "null" || decoder.Decode(field.target) != nil || decoder.Decode(new(any)) != io.EOF {
			return invalidSyncField(field.name, "invalid JSON shape or value")
		}
	}
	return nil
}

func syncConfigDefaults(req models.IssueSyncConfigRequest, cfg *models.IssueSyncConfig) models.IssueSyncConfigRequest {
	req.WorkspaceRepositoryID = cmp.Or(req.WorkspaceRepositoryID, cfg.WorkspaceRepositoryID)
	req.StatusMapping = cmp.Or(req.StatusMapping, cfg.StatusMapping, "{}")
	req.ReverseStatusMapping = cmp.Or(req.ReverseStatusMapping, cfg.ReverseStatusMapping, "{}")
	req.AssigneeMappings = cmp.Or(req.AssigneeMappings, cfg.AssigneeMappings, "{}")
	req.MilestoneMappings = cmp.Or(req.MilestoneMappings, cfg.MilestoneMappings, "{}")
	req.LabelSyncMode = cmp.Or(req.LabelSyncMode, cfg.LabelSyncMode, models.IssueSyncLabelNone)
	req.LabelMappings = cmp.Or(req.LabelMappings, cfg.LabelMappings, "[]")
	req.FilterLabels = cmp.Or(req.FilterLabels, cfg.FilterLabels, "[]")
	req.ItemTypeRules = cmp.Or(req.ItemTypeRules, cfg.ItemTypeRules, "[]")
	req.ItemTypeStatusMappings = cmp.Or(req.ItemTypeStatusMappings, cfg.ItemTypeStatusMappings, "{}")
	return req
}

func (s *IssueSyncService) validateSyncRun(ctx context.Context, cfg *models.IssueSyncConfig) error {
	req := syncConfigDefaults(models.IssueSyncConfigRequest{
		SyncEnabled:       true,
		DefaultItemTypeID: cfg.DefaultItemTypeID,
		DefaultPriorityID: cfg.DefaultPriorityID,
	}, cfg)
	owner, err := repository.NewSCMWorkspaceRepository(s.db).GetActiveRepositoryWorkspaceID(req.WorkspaceRepositoryID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && owner != cfg.WorkspaceID) {
		return invalidSyncField("workspace_repository_id", "select an active repository in this workspace")
	}
	if err != nil {
		return err
	}
	return s.validateSyncMappings(ctx, cfg.WorkspaceID, req)
}

func (s *IssueSyncService) checkSyncSave(ctx context.Context, workspaceID int, req models.IssueSyncConfigRequest) (*models.IssueSyncCapabilities, error) {
	target, err := s.syncTarget(ctx, workspaceID, req.WorkspaceRepositoryID)
	if err != nil {
		return nil, err
	}
	if err := s.validateSyncMappings(ctx, workspaceID, req); err != nil || !req.SyncEnabled {
		return nil, err
	}
	return s.checkSyncAccess(ctx, target, req)
}

func (s *IssueSyncService) validateSyncMappings(ctx context.Context, workspaceID int, req models.IssueSyncConfigRequest) error {
	var mappings issueSyncMappings
	if err := mappings.decode(req); err != nil {
		return err
	}
	if err := s.validateSyncStatuses(workspaceID, req, mappings); err != nil {
		return err
	}
	if req.DefaultPriorityID != nil {
		allowed, err := services.IsPriorityAllowedInWorkspace(s.db, workspaceID, *req.DefaultPriorityID)
		if err != nil {
			return err
		}
		if !allowed {
			return invalidSyncField("default_priority_id", "priority is unavailable in this workspace")
		}
	}
	for login, userID := range mappings.assignees {
		if strings.TrimSpace(login) == "" || userID <= 0 {
			return invalidSyncField("assignee_mappings", "expected a username and a positive user ID")
		}
		allowed, err := s.workspaceUsers.CanAct(ctx, userID, workspaceID)
		if err != nil {
			return err
		}
		if !allowed {
			return invalidSyncField("assignee_mappings", fmt.Sprintf("user %d is not assignable in this workspace", userID))
		}
	}
	planning := repository.NewPlanningRepository(s.db)
	for number, milestoneID := range mappings.milestones {
		if mappingKeyID(number) == 0 || milestoneID <= 0 {
			return invalidSyncField("milestone_mappings", "expected positive milestone numbers and IDs")
		}
		allowed, err := planning.MilestoneUsableInWorkspace(milestoneID, workspaceID)
		if err != nil {
			return err
		}
		if !allowed {
			return invalidSyncField("milestone_mappings", fmt.Sprintf("milestone %d is unavailable in this workspace", milestoneID))
		}
	}
	return s.validateSyncLabels(req.LabelSyncMode, mappings)
}

func (s *IssueSyncService) validateSyncStatuses(workspaceID int, req models.IssueSyncConfigRequest, mappings issueSyncMappings) error {
	for id := range mappings.itemTypeStatusMappings {
		if id <= 0 {
			return invalidSyncField("item_type_status_mappings", "expected positive item type IDs")
		}
	}
	if req.DefaultItemTypeID == nil {
		if req.SyncEnabled || len(mappings.statuses) > 0 || len(mappings.reverse) > 0 || len(mappings.itemTypeRules) > 0 {
			return invalidSyncField("default_item_type_id", "select an item type before mapping statuses or enabling sync")
		}
		return nil
	}
	types, err := repository.NewItemTypeRepository(s.db).ListForWorkspace(workspaceID)
	if err != nil {
		return err
	}
	typeByID := make(map[int]models.ItemType, len(types))
	for _, itemType := range types {
		typeByID[itemType.ID] = itemType
	}
	if !slices.ContainsFunc(types, func(t models.ItemType) bool {
		return t.ID == *req.DefaultItemTypeID && t.HierarchyLevel != models.HierarchyLevelGenericSubtask
	}) {
		return invalidSyncField("default_item_type_id", "item type is unavailable for imported issues in this workspace")
	}
	if req.SyncEnabled && (mappings.statuses["open"] <= 0 || mappings.statuses["closed"] <= 0) {
		return invalidSyncField("status_mapping", "both open and closed must map to a status before enabling sync")
	}
	workflow, err := services.NewWorkflowService(s.db).GetWorkflowIDForItem(workspaceID, req.DefaultItemTypeID)
	if err != nil {
		return err
	}
	if workflow == nil {
		return invalidSyncField("default_item_type_id", "item type has no workflow")
	}
	statuses, err := repository.NewStatusRepository(s.db).ListForWorkflow(*workflow)
	if err != nil {
		return err
	}
	allowed := make(map[int]bool, len(statuses))
	for _, status := range statuses {
		allowed[status.ID] = true
	}
	if err := validateStatusMappingValues(mappings.statuses, mappings.reverse, allowed, "status_mapping", "reverse_status_mapping"); err != nil {
		return err
	}
	if len(mappings.itemTypeRules) == 0 {
		return nil
	}

	tempConfig := &models.IssueSyncConfig{
		WorkspaceID:            workspaceID,
		StatusMapping:          req.StatusMapping,
		ReverseStatusMapping:   req.ReverseStatusMapping,
		DefaultItemTypeID:      req.DefaultItemTypeID,
		ItemTypeStatusMappings: req.ItemTypeStatusMappings,
	}
	allowedByType := map[int]map[int]bool{*req.DefaultItemTypeID: allowed}
	for _, rule := range mappings.itemTypeRules {
		if strings.TrimSpace(rule.GitHubLabel) == "" || rule.ItemTypeID <= 0 {
			return invalidSyncField("item_type_rules", "expected nonempty remote labels and positive item type IDs")
		}
		itemType, ok := typeByID[rule.ItemTypeID]
		if !ok || itemType.HierarchyLevel == models.HierarchyLevelGenericSubtask {
			return invalidSyncField("item_type_rules", fmt.Sprintf("item type %d is unavailable for imported issues in this workspace", rule.ItemTypeID))
		}
		typeAllowed, ok := allowedByType[rule.ItemTypeID]
		if !ok {
			ruleWorkflow, err := services.NewWorkflowService(s.db).GetWorkflowIDForItem(workspaceID, &rule.ItemTypeID)
			if err != nil {
				return err
			}
			if ruleWorkflow == nil {
				return invalidSyncField("item_type_rules", fmt.Sprintf("item type %d has no workflow", rule.ItemTypeID))
			}
			ruleStatuses, err := repository.NewStatusRepository(s.db).ListForWorkflow(*ruleWorkflow)
			if err != nil {
				return err
			}
			typeAllowed = make(map[int]bool, len(ruleStatuses))
			for _, status := range ruleStatuses {
				typeAllowed[status.ID] = true
			}
			allowedByType[rule.ItemTypeID] = typeAllowed
		}
		forward, reverse, found, err := s.syncMappingsForItemType(tempConfig, &rule.ItemTypeID)
		if err != nil {
			return invalidSyncField("item_type_status_mappings", err.Error())
		}
		if !found || forward["open"] <= 0 || forward["closed"] <= 0 {
			return invalidSyncField("item_type_status_mappings", fmt.Sprintf("map open and closed statuses for item type %d before using it in a rule", rule.ItemTypeID))
		}
		if err := validateStatusMappingValues(forward, reverse, typeAllowed, "item_type_status_mappings", "item_type_status_mappings"); err != nil {
			return err
		}
	}
	return nil
}

func validateStatusMappingValues(statuses map[string]int, reverse map[string]string, allowed map[int]bool, statusField, reverseField string) error {
	for state, id := range statuses {
		if !validIssueState(state) || !allowed[id] {
			return invalidSyncField(statusField, "map open or closed to a status in the selected workflow")
		}
	}
	for key, state := range reverse {
		if !validIssueState(state) || !allowed[mappingKeyID(key)] {
			return invalidSyncField(reverseField, "map a status ID in the selected workflow to open or closed")
		}
	}
	return nil
}

func (s *IssueSyncService) validateSyncLabels(mode models.IssueSyncLabelMode, mappings issueSyncMappings) error {
	switch mode {
	case "", models.IssueSyncLabelMirror, models.IssueSyncLabelMapped, models.IssueSyncLabelNone:
	default:
		return invalidSyncField("label_sync_mode", "must be one of: mirror, mapped, none")
	}
	for _, label := range mappings.filters {
		if strings.TrimSpace(label) == "" {
			return invalidSyncField("filter_labels", "expected nonempty label names")
		}
	}
	labels := repository.NewLabelRepository(s.db)
	seen := make(map[string]bool)
	for _, mapping := range mappings.labels {
		if strings.TrimSpace(mapping.GitHubLabel) == "" || seen[mapping.GitHubLabel] || mapping.WindshiftLabelID <= 0 {
			return invalidSyncField("label_mappings", "expected unique remote label names and positive label IDs")
		}
		seen[mapping.GitHubLabel] = true
		_, err := labels.GetByID(mapping.WindshiftLabelID)
		if errors.Is(err, repository.ErrNotFound) {
			return invalidSyncField("label_mappings", fmt.Sprintf("label %d does not exist", mapping.WindshiftLabelID))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
