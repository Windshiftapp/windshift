package scm

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"windshift/internal/models"
	"windshift/internal/services"
)

func parseForwardStatusMapping(raw string) (map[string]int, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]int{}, nil
	}
	var mapping map[string]int
	if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
		return nil, fmt.Errorf("parse status mapping: %w", err)
	}
	if mapping == nil {
		mapping = map[string]int{}
	}
	return mapping, nil
}

func parseReverseStatusMapping(raw string) (map[string]string, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]string{}, nil
	}
	var mapping map[string]string
	if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
		return nil, fmt.Errorf("parse reverse status mapping: %w", err)
	}
	if mapping == nil {
		mapping = map[string]string{}
	}
	return mapping, nil
}

func parseItemTypeStatusMappings(raw string) (map[int]models.IssueSyncItemTypeStatusMapping, error) {
	if strings.TrimSpace(raw) == "" {
		return map[int]models.IssueSyncItemTypeStatusMapping{}, nil
	}
	var decoded map[int]models.IssueSyncItemTypeStatusMapping
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, fmt.Errorf("parse item type status mappings: %w", err)
	}
	mappings := make(map[int]models.IssueSyncItemTypeStatusMapping, len(decoded))
	for id, entry := range decoded {
		if id <= 0 {
			return nil, fmt.Errorf("item type status mappings require positive item type IDs")
		}
		if entry.StatusMapping == nil {
			entry.StatusMapping = map[string]int{}
		}
		if entry.ReverseStatusMapping == nil {
			entry.ReverseStatusMapping = map[string]string{}
		}
		mappings[id] = entry
	}
	return mappings, nil
}

func isDefaultIssueItemType(config *models.IssueSyncConfig, itemTypeID *int) bool {
	if itemTypeID == nil || config.DefaultItemTypeID == nil {
		return true
	}
	return *itemTypeID == *config.DefaultItemTypeID
}

func resolveIssueItemType(config *models.IssueSyncConfig, issue *Issue) *int {
	if config.ItemTypeRules != "" && config.ItemTypeRules != "[]" {
		var rules []models.IssueSyncItemTypeRule
		if json.Unmarshal([]byte(config.ItemTypeRules), &rules) == nil {
			present := make(map[string]bool, len(issue.Labels))
			for _, label := range issue.Labels {
				present[strings.ToLower(strings.TrimSpace(label.Name))] = true
			}
			for _, rule := range rules {
				if rule.ItemTypeID > 0 && present[strings.ToLower(strings.TrimSpace(rule.GitHubLabel))] {
					id := rule.ItemTypeID
					return &id
				}
			}
		}
	}
	if config.DefaultItemTypeID == nil {
		return nil
	}
	id := *config.DefaultItemTypeID
	return &id
}

func (s *IssueSyncService) syncWorkflowForItemType(workspaceID, itemTypeID int) (*int, error) {
	id := itemTypeID
	return services.NewWorkflowService(s.db).GetWorkflowIDForItem(workspaceID, &id)
}

// syncMappingsForItemType resolves the forward and reverse status mappings for
// an item type. The default type uses the legacy fields; other types use their
// own entry or reuse the mapping of a type sharing the same workflow.
func (s *IssueSyncService) syncMappingsForItemType(config *models.IssueSyncConfig, itemTypeID *int) (forward map[string]int, reverse map[string]string, found bool, err error) {
	if isDefaultIssueItemType(config, itemTypeID) {
		forward, err := parseForwardStatusMapping(config.StatusMapping)
		if err != nil {
			return nil, nil, false, err
		}
		reverse, err := parseReverseStatusMapping(config.ReverseStatusMapping)
		if err != nil {
			return nil, nil, false, err
		}
		return forward, reverse, true, nil
	}

	mappings, err := parseItemTypeStatusMappings(config.ItemTypeStatusMappings)
	if err != nil {
		return nil, nil, false, err
	}
	if entry, ok := mappings[*itemTypeID]; ok {
		return entry.StatusMapping, entry.ReverseStatusMapping, true, nil
	}

	targetWorkflow, err := s.syncWorkflowForItemType(config.WorkspaceID, *itemTypeID)
	if err != nil {
		return nil, nil, false, fmt.Errorf("resolve workflow for item type %d: %w", *itemTypeID, err)
	}
	if targetWorkflow == nil {
		return nil, nil, false, nil
	}

	if config.DefaultItemTypeID != nil && *config.DefaultItemTypeID != *itemTypeID {
		forward, err := parseForwardStatusMapping(config.StatusMapping)
		if err != nil {
			return nil, nil, false, err
		}
		if len(forward) > 0 {
			defaultWorkflow, err := s.syncWorkflowForItemType(config.WorkspaceID, *config.DefaultItemTypeID)
			if err != nil {
				return nil, nil, false, fmt.Errorf("resolve default workflow: %w", err)
			}
			if defaultWorkflow != nil && *defaultWorkflow == *targetWorkflow {
				reverseMap, err := parseReverseStatusMapping(config.ReverseStatusMapping)
				if err != nil {
					return nil, nil, false, err
				}
				return forward, reverseMap, true, nil
			}
		}
	}

	ids := make([]int, 0, len(mappings))
	for id := range mappings {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, candidateID := range ids {
		if candidateID == *itemTypeID {
			continue
		}
		entry := mappings[candidateID]
		if len(entry.StatusMapping) == 0 {
			continue
		}
		candidateWorkflow, err := s.syncWorkflowForItemType(config.WorkspaceID, candidateID)
		if err != nil {
			return nil, nil, false, fmt.Errorf("resolve workflow for item type %d: %w", candidateID, err)
		}
		if candidateWorkflow != nil && *candidateWorkflow == *targetWorkflow {
			return entry.StatusMapping, entry.ReverseStatusMapping, true, nil
		}
	}
	return nil, nil, false, nil
}

func (s *IssueSyncService) resolveIssueStatusID(config *models.IssueSyncConfig, itemTypeID *int, ghState string) (int, error) {
	forward, _, found, err := s.syncMappingsForItemType(config, itemTypeID)
	if err != nil {
		return 0, invalidSyncField("status_mapping", err.Error())
	}
	if !found || !validIssueState(ghState) || forward[ghState] <= 0 {
		return 0, invalidSyncField("status_mapping", "missing or invalid mapping for remote issue state")
	}
	return forward[ghState], nil
}

func (s *IssueSyncService) recordSyncWarning(configID int, message string) {
	if configID <= 0 || message == "" {
		return
	}
	if err := requireSyncWrite(s.db.ExecWrite(
		"UPDATE issue_sync_configs SET last_sync_warning = ?, updated_at = ? WHERE id = ?",
		message, time.Now(), configID)); err != nil {
		slog.Error("record issue sync warning", "config_id", configID, "error", err)
	}
}

func (s *IssueSyncService) clearSyncWarning(configID int) {
	if configID <= 0 {
		return
	}
	if _, err := s.db.ExecWrite(
		"UPDATE issue_sync_configs SET last_sync_warning = NULL, updated_at = ? WHERE id = ? AND last_sync_warning IS NOT NULL",
		time.Now(), configID); err != nil {
		slog.Error("clear issue sync warning", "config_id", configID, "error", err)
	}
}
