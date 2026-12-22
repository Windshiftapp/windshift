package jiraimport

import (
	"fmt"

	"windshift/internal/models"
)

// ItemTypeLevels holds the hierarchy levels for item types created from Jira
// issue types. The scales run in opposite directions: Jira counts up from its
// standard issue types, Windshift counts down from initiatives.
type ItemTypeLevels struct {
	initiative int
	epic       int
	standard   int
}

// ItemTypeLevels reads the levels of the built-in item types, so created types
// follow a hierarchy that an administrator has rearranged.
func (s *Service) ItemTypeLevels() (ItemTypeLevels, error) {
	levels := ItemTypeLevels{initiative: 0, epic: 1, standard: 3}
	itemTypes, err := s.itemTypes.List(nil)
	if err != nil {
		return levels, fmt.Errorf("list item types for Jira levels: %w", err)
	}
	for idx := range itemTypes {
		switch itemTypes[idx].BuiltinKey {
		case "initiative":
			levels.initiative = itemTypes[idx].HierarchyLevel
		case "epic":
			levels.epic = itemTypes[idx].HierarchyLevel
		case "task":
			levels.standard = itemTypes[idx].HierarchyLevel
		}
	}
	return levels, nil
}

// ForJira returns the Windshift level for a Jira issue type.
func (l ItemTypeLevels) ForJira(jiraLevel int, subtask bool) int {
	switch {
	case subtask || jiraLevel < 0:
		return models.HierarchyLevelGenericSubtask
	case jiraLevel == 0:
		return l.standard
	case jiraLevel == 1:
		return l.epic
	default:
		return l.initiative
	}
}
