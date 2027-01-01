package webhook

import (
	"encoding/json"
	"fmt"
	"time"

	"windshift/internal/markdown"
	"windshift/internal/models"
)

// webhookItemPayload is the item projection delivered in webhook payloads.
// It preserves the serialized contract previously produced by the retired
// REST v1 item DTO mapper, without depending on that API package.
type webhookItemPayload struct {
	ID                  int                       `json:"id"`
	WorkspaceID         int                       `json:"workspace_id"`
	WorkspaceKey        string                    `json:"workspace_key"`
	Key                 string                    `json:"key"`
	WorkspaceItemNumber int                       `json:"workspace_item_number"`
	Title               string                    `json:"title"`
	Description         string                    `json:"description,omitempty"`
	DescriptionHTML     string                    `json:"description_html,omitempty"`
	IsTask              bool                      `json:"is_task"`
	DueDate             *time.Time                `json:"due_date,omitempty"`
	StartDate           *time.Time                `json:"start_date,omitempty"`
	EndDate             *time.Time                `json:"end_date,omitempty"`
	CustomFields        map[string]any            `json:"custom_fields,omitempty"`
	ParentID            *int                      `json:"parent_id,omitempty"`
	Status              *webhookStatusSummary     `json:"status,omitempty"`
	Priority            *webhookPrioritySummary   `json:"priority,omitempty"`
	ItemType            *webhookItemTypeSummary   `json:"item_type,omitempty"`
	Assignee            *webhookUserSummary       `json:"assignee,omitempty"`
	Creator             *webhookUserSummary       `json:"creator,omitempty"`
	Workspace           *webhookWorkspaceSummary  `json:"workspace,omitempty"`
	Milestones          []webhookMilestoneSummary `json:"milestones,omitempty"`
	Iteration           *webhookIterationSummary  `json:"iteration,omitempty"`
	Project             *webhookProjectSummary    `json:"project,omitempty"`
	CreatedAt           time.Time                 `json:"created_at"`
	UpdatedAt           time.Time                 `json:"updated_at"`
	CompletedAt         *time.Time                `json:"completed_at,omitempty"`
}

type webhookStatusSummary struct {
	ID                 int    `json:"id"`
	BuiltinKey         string `json:"builtin_key,omitempty"`
	Name               string `json:"name"`
	CategoryID         int    `json:"category_id"`
	CategoryBuiltinKey string `json:"category_builtin_key,omitempty"`
	CategoryName       string `json:"category_name,omitempty"`
	CategoryColor      string `json:"category_color,omitempty"`
	IsCompleted        bool   `json:"is_completed,omitempty"`
}

type webhookPrioritySummary struct {
	ID         int    `json:"id"`
	BuiltinKey string `json:"builtin_key,omitempty"`
	Name       string `json:"name"`
	Icon       string `json:"icon,omitempty"`
	Color      string `json:"color,omitempty"`
}

type webhookItemTypeSummary struct {
	ID             int    `json:"id"`
	BuiltinKey     string `json:"builtin_key,omitempty"`
	Name           string `json:"name"`
	Icon           string `json:"icon,omitempty"`
	Color          string `json:"color,omitempty"`
	HierarchyLevel int    `json:"hierarchy_level"`
}

type webhookUserSummary struct {
	ID        int    `json:"id"`
	Email     string `json:"email"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	FullName  string `json:"full_name"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

type webhookWorkspaceSummary struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Key  string `json:"key"`
}

type webhookMilestoneSummary struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	TargetDate *string `json:"target_date,omitempty"`
	Status     string  `json:"status"`
}

type webhookIterationSummary struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Status    string `json:"status"`
}

type webhookProjectSummary struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func mapWebhookItemPayload(item *models.Item) *webhookItemPayload {
	if item == nil {
		return nil
	}
	payload := &webhookItemPayload{
		ID:                  item.ID,
		WorkspaceID:         item.WorkspaceID,
		WorkspaceKey:        item.WorkspaceKey,
		Key:                 fmt.Sprintf("%s-%d", item.WorkspaceKey, item.WorkspaceItemNumber),
		WorkspaceItemNumber: item.WorkspaceItemNumber,
		Title:               item.Title,
		Description:         item.Description,
		IsTask:              item.IsTask,
		DueDate:             item.DueDate,
		StartDate:           item.StartDate,
		EndDate:             item.EndDate,
		CustomFields:        item.CustomFieldValues,
		ParentID:            item.ParentID,
		CreatedAt:           item.CreatedAt,
		UpdatedAt:           item.UpdatedAt,
		CompletedAt:         item.CompletedAt,
	}
	payload.DescriptionHTML, _ = markdown.Render(item.Description)

	if item.StatusID != nil {
		payload.Status = &webhookStatusSummary{
			ID:         *item.StatusID,
			BuiltinKey: item.StatusBuiltinKey,
			Name:       item.StatusName,
		}
	}
	if item.PriorityID != nil {
		payload.Priority = &webhookPrioritySummary{
			ID:         *item.PriorityID,
			BuiltinKey: item.PriorityBuiltinKey,
			Name:       item.PriorityName,
			Icon:       item.PriorityIcon,
			Color:      item.PriorityColor,
		}
	}
	if item.ItemTypeID != nil {
		payload.ItemType = &webhookItemTypeSummary{
			ID:         *item.ItemTypeID,
			BuiltinKey: item.ItemTypeBuiltinKey,
			Name:       item.ItemTypeName,
		}
	}
	if item.AssigneeID != nil {
		payload.Assignee = &webhookUserSummary{
			ID:        *item.AssigneeID,
			FullName:  item.AssigneeName,
			Email:     item.AssigneeEmail,
			AvatarURL: item.AssigneeAvatar,
		}
	}
	if item.CreatorID != nil {
		payload.Creator = &webhookUserSummary{
			ID:       *item.CreatorID,
			FullName: item.CreatorName,
			Email:    item.CreatorEmail,
		}
	}
	if item.WorkspaceName != "" {
		payload.Workspace = &webhookWorkspaceSummary{
			ID:   item.WorkspaceID,
			Name: item.WorkspaceName,
			Key:  item.WorkspaceKey,
		}
	}
	if len(item.Milestones) > 0 {
		milestones := make([]webhookMilestoneSummary, 0, len(item.Milestones))
		for _, milestone := range item.Milestones {
			milestones = append(milestones, webhookMilestoneSummary{ID: milestone.ID, Name: milestone.Name})
		}
		payload.Milestones = milestones
	}
	if item.IterationID != nil {
		payload.Iteration = &webhookIterationSummary{
			ID:   *item.IterationID,
			Name: item.IterationName,
		}
	}
	if item.ProjectID != nil {
		payload.Project = &webhookProjectSummary{
			ID:   *item.ProjectID,
			Name: item.ProjectName,
		}
	}
	return payload
}

func marshalWebhookItemPayload(item *models.Item) ([]byte, error) {
	payload, err := json.Marshal(mapWebhookItemPayload(item))
	if err != nil {
		return nil, fmt.Errorf("serialize webhook item: %w", err)
	}
	return payload, nil
}
