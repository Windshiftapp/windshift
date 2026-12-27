package services

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"windshift/internal/repository"
)

// last review: ser, 080626

// StatusBreakdown represents item counts per status category in a progress report.
// Used by both milestones and iterations.
type StatusBreakdown struct {
	CategoryName       string `json:"category_name"`
	CategoryBuiltinKey string `json:"category_builtin_key,omitempty"`
	CategoryColor      string `json:"category_color,omitempty"`
	ItemCount          int    `json:"item_count"`
	IsCompleted        bool   `json:"is_completed"`
}

// ProgressItem represents a work item in a progress report.
// Used by both milestones and iterations.
type ProgressItem struct {
	ID                 int    `json:"id"`
	Title              string `json:"title"`
	WorkspaceID        int    `json:"workspace_id"`
	WorkspaceKey       string `json:"workspace_key"`
	ItemNumber         int    `json:"item_number"`
	ItemTypeName       string `json:"item_type_name,omitempty"`
	ItemTypeIcon       string `json:"item_type_icon,omitempty"`
	ItemTypeColor      string `json:"item_type_color,omitempty"`
	StatusName         string `json:"status_name,omitempty"`
	StatusBuiltinKey   string `json:"status_builtin_key,omitempty"`
	StatusColor        string `json:"status_color,omitempty"`
	PriorityName       string `json:"priority_name,omitempty"`
	PriorityBuiltinKey string `json:"priority_builtin_key,omitempty"`
	PriorityColor      string `json:"priority_color,omitempty"`
	AssigneeName       string `json:"assignee_name,omitempty"`
	AssigneeAvatar     string `json:"assignee_avatar,omitempty"`
}

// progressAccumulator collects items and computes progress stats.
type progressAccumulator struct {
	TotalItems      int
	CompletedItems  int
	PercentComplete float64
	StatusBreakdown []StatusBreakdown
	ItemsByCategory map[string][]ProgressItem
}

// progressPageSize matches the item repository's pagination cap.
const progressPageSize = 1000

// planningWorkspaceFilter returns a fail-closed SQL suffix for a trusted
// workspace column. Planning reports are often attached to global objects, but
// their items and test sets remain workspace-scoped; every report query must
// therefore carry the caller's visible workspace IDs.
func planningWorkspaceFilter(column string, workspaceIDs []int) (whereClause string, queryArgs []any) {
	if len(workspaceIDs) == 0 {
		return " AND 1=0", nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(workspaceIDs)), ",")
	args := make([]any, len(workspaceIDs))
	for i, id := range workspaceIDs {
		args[i] = id
	}
	return " AND " + column + " IN (" + placeholders + ")", args
}

func newProgressAccumulator() *progressAccumulator {
	return &progressAccumulator{
		StatusBreakdown: []StatusBreakdown{},
		ItemsByCategory: make(map[string][]ProgressItem),
	}
}

func (a *progressAccumulator) addItem(item repository.ProgressItemRow) {
	categoryName := "No Status"
	categoryBuiltinKey := ""
	categoryColor := "#9ca3af"
	statusColor := ""
	isCompleted := false
	if item.CategoryName.Valid {
		categoryName = item.CategoryName.String
		categoryBuiltinKey = item.CategoryBuiltinKey
		categoryColor = item.CategoryColor
		isCompleted = item.IsCompleted.Valid && item.IsCompleted.Bool
	}
	if item.StatusID != nil && item.CategoryName.Valid {
		statusColor = categoryColor
	}

	entry := a.ItemsByCategory[categoryName]
	if len(entry) == 0 {
		found := false
		for i := range a.StatusBreakdown {
			if a.StatusBreakdown[i].CategoryName == categoryName {
				found = true
				break
			}
		}
		if !found {
			a.StatusBreakdown = append(a.StatusBreakdown, StatusBreakdown{
				CategoryName:       categoryName,
				CategoryBuiltinKey: categoryBuiltinKey,
				CategoryColor:      categoryColor,
				IsCompleted:        isCompleted,
			})
		}
	}
	for i := range a.StatusBreakdown {
		if a.StatusBreakdown[i].CategoryName == categoryName {
			a.StatusBreakdown[i].ItemCount++
			break
		}
	}
	entry = append(entry, ProgressItem{
		ID:                 item.ID,
		Title:              item.Title,
		WorkspaceID:        item.WorkspaceID,
		WorkspaceKey:       item.WorkspaceKey,
		ItemNumber:         item.WorkspaceItemNumber,
		ItemTypeName:       item.ItemTypeName,
		ItemTypeIcon:       item.ItemTypeIcon,
		ItemTypeColor:      item.ItemTypeColor,
		StatusName:         item.StatusName.String,
		StatusBuiltinKey:   item.StatusBuiltinKey,
		StatusColor:        statusColor,
		PriorityName:       item.PriorityName.String,
		PriorityBuiltinKey: item.PriorityBuiltinKey,
		PriorityColor:      item.PriorityColor,
		AssigneeName:       item.AssigneeName.String,
		AssigneeAvatar:     item.AssigneeAvatar.String,
	})
	a.ItemsByCategory[categoryName] = entry
	a.TotalItems++
	if isCompleted {
		a.CompletedItems++
	}
}

func finalizeProgressAccumulator(acc *progressAccumulator) *progressAccumulator {
	if acc.StatusBreakdown == nil {
		acc.StatusBreakdown = []StatusBreakdown{}
	}
	slices.SortFunc(acc.StatusBreakdown, func(a, b StatusBreakdown) int {
		if order := cmp.Compare(progressCategoryOrder(a), progressCategoryOrder(b)); order != 0 {
			return order
		}
		return strings.Compare(a.CategoryName, b.CategoryName)
	})
	if acc.TotalItems > 0 {
		acc.PercentComplete = float64(acc.CompletedItems) / float64(acc.TotalItems) * 100.0
	}
	return acc
}

// buildProgressReport lists all items matching the given filters (e.g.
// MilestoneID or IterationID) through the item repository and computes
// progress stats, grouping items by status category.
func (s *PlanningService) buildProgressReport(filters repository.ItemFilters, workspaceIDs []int) (*progressAccumulator, error) {
	acc := newProgressAccumulator()
	if len(workspaceIDs) == 0 {
		return finalizeProgressAccumulator(acc), nil
	}

	// Keyset pages over a report-specific narrow read: no count query, no OFFSET
	// rescan, and no description/custom-field/calendar payload.
	var afterNumber, afterID int
	for {
		rows, more, err := s.items.ListProgressItems(context.Background(), repository.ItemListParams{
			WorkspaceIDs: workspaceIDs,
			Filters:      filters,
		}, afterNumber, afterID, progressPageSize)
		if err != nil {
			return nil, fmt.Errorf("failed to query progress items: %w", err)
		}

		for _, item := range rows {
			acc.addItem(item)
		}

		if !more || len(rows) == 0 {
			break
		}
		last := rows[len(rows)-1]
		afterNumber = last.WorkspaceItemNumber
		afterID = last.ID
	}

	return finalizeProgressAccumulator(acc), nil
}

// BuildIterationProgressBatch pages workspace-visible items once for every
// permitted iteration and groups each report by iteration ID.
func (s *PlanningService) BuildIterationProgressBatch(iterations map[int]*IterationResult, iterationIDs, workspaceIDs []int) (map[int]*IterationProgressReport, error) {
	reports := make(map[int]*IterationProgressReport, len(iterationIDs))
	accumulators := make(map[int]*progressAccumulator, len(iterationIDs))
	permitted := make([]int, 0, len(iterationIDs))
	for _, id := range iterationIDs {
		iter := iterations[id]
		if iter == nil {
			continue
		}
		startDate, endDate := iter.rawStartDate, iter.rawEndDate
		if startDate == "" {
			startDate = iter.StartDate
		}
		if endDate == "" {
			endDate = iter.EndDate
		}
		report := &IterationProgressReport{
			IterationID:   id,
			IterationName: iter.Name,
			Description:   iter.Description,
			StartDate:     startDate,
			EndDate:       endDate,
			Status:        iter.Status,
			TypeColor:     iter.TypeColor,
		}
		reports[id] = report
		accumulators[id] = newProgressAccumulator()
		permitted = append(permitted, id)
	}
	if len(permitted) == 0 {
		return reports, nil
	}
	if len(workspaceIDs) > 0 {
		filters := repository.ItemFilters{IterationIDs: permitted}
		var afterNumber, afterID int
		for {
			rows, more, err := s.items.ListProgressItems(context.Background(), repository.ItemListParams{
				WorkspaceIDs: workspaceIDs,
				Filters:      filters,
			}, afterNumber, afterID, progressPageSize)
			if err != nil {
				return nil, fmt.Errorf("failed to query progress items: %w", err)
			}
			for _, item := range rows {
				if item.IterationID == nil {
					continue
				}
				if acc := accumulators[*item.IterationID]; acc != nil {
					acc.addItem(item)
				}
			}
			if !more || len(rows) == 0 {
				break
			}
			last := rows[len(rows)-1]
			afterNumber = last.WorkspaceItemNumber
			afterID = last.ID
		}
	}
	for _, id := range permitted {
		acc := finalizeProgressAccumulator(accumulators[id])
		report := reports[id]
		report.TotalItems = acc.TotalItems
		report.CompletedItems = acc.CompletedItems
		report.PercentComplete = acc.PercentComplete
		report.StatusBreakdown = acc.StatusBreakdown
		report.ItemsByCategory = acc.ItemsByCategory
	}
	return reports, nil
}

func progressCategoryOrder(category StatusBreakdown) int {
	switch category.CategoryBuiltinKey {
	case "to_do":
		return 0
	case "in_progress":
		return 1
	case "done":
		return 3
	}
	if category.IsCompleted {
		return 3
	}
	if category.CategoryName == "No Status" {
		return 4
	}
	return 2
}
