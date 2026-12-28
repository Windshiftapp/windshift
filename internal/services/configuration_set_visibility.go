package services

import "windshift/internal/models"

// FilterConfigurationSetWorkspaces projects workspace assignments down to the
// workspaces the viewer can access. Configuration-set definitions remain a
// global catalog, but the names and IDs of tenant workspaces assigned to a set
// must not cross the caller's workspace boundary.
func FilterConfigurationSetWorkspaces(sets []*models.ConfigurationSet, allowedWorkspaceIDs map[int]bool) {
	for _, set := range sets {
		if set == nil || len(set.WorkspaceIDs) == 0 {
			continue
		}
		ids := make([]int, 0, len(set.WorkspaceIDs))
		names := make([]string, 0, len(set.WorkspaceIDs))
		for i, workspaceID := range set.WorkspaceIDs {
			if !allowedWorkspaceIDs[workspaceID] {
				continue
			}
			ids = append(ids, workspaceID)
			if i < len(set.Workspaces) {
				names = append(names, set.Workspaces[i])
			}
		}
		set.WorkspaceIDs = ids
		set.Workspaces = names
	}
}
