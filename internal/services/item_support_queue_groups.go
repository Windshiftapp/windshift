package services

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"windshift/internal/models"
	"windshift/internal/repository"
)

// QueueGroupView is one group of the support-queue panel. Total counts the
// distinct tickets matched by the group's queues that the reader can see.
type QueueGroupView struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
	Position    int    `json:"position"`
	Total       int64  `json:"total"`
}

// QueueLayoutView is the support-queue panel of a scope for one reader: its
// groups and the queues the reader may see, both in panel order. CanManage
// reports whether the reader may change queues, groups and the layout.
type QueueLayoutView struct {
	Groups    []QueueGroupView `json:"groups"`
	Queues    []QueueView      `json:"queues"`
	CanManage bool             `json:"can_manage"`
	// HiddenBuiltins lists the built-in presets hidden in this scope so a
	// manager can restore them. It is empty for readers who cannot manage.
	HiddenBuiltins []HiddenBuiltinQueue `json:"hidden_builtins"`
}

// HiddenBuiltinQueue names a built-in preset hidden in a scope.
type HiddenBuiltinQueue struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// QueueGroupInput is the payload for creating or editing a queue group. On
// an edit, a field whose Set flag is false keeps its stored value.
type QueueGroupInput struct {
	NameSet        bool
	Name           string
	DescriptionSet bool
	Description    *string
	ColorSet       bool
	Color          *string
}

// QueueRef addresses one queue of a layout: a custom queue by ID or a
// built-in preset by Key.
type QueueRef struct {
	ID  int
	Key string
}

// QueueLayoutGroup is one group of a saved layout with its queues in order.
type QueueLayoutGroup struct {
	ID     int
	Queues []QueueRef
}

// QueueLayoutInput is the panel order to save: groups in order, each with its
// queues, then the ungrouped queues. Groups and queues left out keep their
// place.
type QueueLayoutInput struct {
	Groups    []QueueLayoutGroup
	Ungrouped []QueueRef
}

var queueGroupColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// GetQueueLayout returns the scope's panel for the user with queue counts and
// group totals.
func (s *ItemApplicationService) GetQueueLayout(ctx context.Context, userID, workspaceID int, collectionID *int) (*QueueLayoutView, error) {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeQueueRead(userID, scope); err != nil {
		return nil, err
	}
	return s.resolveQueueLayout(ctx, userID, scope, true)
}

// CreateQueueGroup appends a group to a scope's panel.
func (s *ItemApplicationService) CreateQueueGroup(actor AuditActor, workspaceID int, collectionID *int, input QueueGroupInput) (*QueueGroupView, error) {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeQueueWrite(actor.UserID, scope); err != nil {
		return nil, err
	}
	group := &models.QueueGroup{WorkspaceID: scope.WorkspaceID, CollectionID: scope.CollectionID}
	input.NameSet = true
	if err := applyQueueGroupInput(group, input); err != nil {
		return nil, err
	}
	createdBy := actor.UserID
	group.CreatedBy = &createdBy
	created, err := repository.NewQueueGroupRepository(s.db).Create(group)
	if err != nil {
		return nil, err
	}
	view := queueGroupViewFromModel(created)
	return &view, nil
}

// UpdateQueueGroup renames a group or changes its description or color.
func (s *ItemApplicationService) UpdateQueueGroup(actor AuditActor, groupID int, input QueueGroupInput) (*QueueGroupView, error) {
	repo := repository.NewQueueGroupRepository(s.db)
	group, err := repo.GetByID(groupID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeQueueWrite(actor.UserID, QueueScope{WorkspaceID: group.WorkspaceID, CollectionID: group.CollectionID}); err != nil {
		return nil, err
	}
	if err := applyQueueGroupInput(group, input); err != nil {
		return nil, err
	}
	if err := repo.Update(group); err != nil {
		return nil, err
	}
	view := queueGroupViewFromModel(group)
	return &view, nil
}

// DeleteQueueGroup removes a group; its queues stay in the scope, ungrouped.
func (s *ItemApplicationService) DeleteQueueGroup(actor AuditActor, groupID int) error {
	repo := repository.NewQueueGroupRepository(s.db)
	group, err := repo.GetByID(groupID)
	if err != nil {
		return err
	}
	if err := s.authorizeQueueWrite(actor.UserID, QueueScope{WorkspaceID: group.WorkspaceID, CollectionID: group.CollectionID}); err != nil {
		return err
	}
	return repo.Delete(groupID)
}

// SaveQueueLayout stores the panel order of a scope for every user: the order
// of the groups and the group and position of each listed queue. The whole
// layout is written in one transaction. A built-in preset placed away from
// its catalog default gets an override row.
func (s *ItemApplicationService) SaveQueueLayout(ctx context.Context, actor AuditActor, workspaceID int, collectionID *int, input QueueLayoutInput) (*QueueLayoutView, error) {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeQueueWrite(actor.UserID, scope); err != nil {
		return nil, err
	}
	groupOrder, placements, err := s.planQueueLayout(actor.UserID, scope, input)
	if err != nil {
		return nil, err
	}
	if err := repository.NewQueueRepository(s.db).ApplyLayout(scope.WorkspaceID, scope.CollectionID, groupOrder, placements); err != nil {
		return nil, err
	}
	return s.resolveQueueLayout(ctx, actor.UserID, scope, true)
}

// planQueueLayout validates a layout against the scope's stored groups and
// queues and turns it into repository placements.
func (s *ItemApplicationService) planQueueLayout(userID int, scope QueueScope, input QueueLayoutInput) ([]int, []repository.QueuePlacement, error) {
	groups, err := repository.NewQueueGroupRepository(s.db).ListByScope(scope.WorkspaceID, scope.CollectionID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := repository.NewQueueRepository(s.db).ListByScope(scope.WorkspaceID, scope.CollectionID)
	if err != nil {
		return nil, nil, err
	}
	scopeGroups := make(map[int]bool, len(groups))
	for _, group := range groups {
		scopeGroups[group.ID] = true
	}
	customQueues := make(map[int]bool, len(rows))
	for _, row := range rows {
		if row.BuiltinKey == nil {
			customQueues[row.ID] = true
		}
	}

	seenGroups := make(map[int]bool, len(input.Groups))
	seenQueues := make(map[string]bool)
	groupOrder := make([]int, 0, len(input.Groups))
	placements := make([]repository.QueuePlacement, 0)
	place := func(refs []QueueRef, groupID *int) error {
		for position, ref := range refs {
			placement, key, err := s.planQueuePlacement(userID, scope, customQueues, ref, groupID, position)
			if err != nil {
				return err
			}
			if seenQueues[key] {
				return queueValidation("a queue appears more than once in the layout")
			}
			seenQueues[key] = true
			placements = append(placements, placement)
		}
		return nil
	}
	for _, group := range input.Groups {
		if !scopeGroups[group.ID] {
			return nil, nil, queueValidation("layout names a group outside this queue scope")
		}
		if seenGroups[group.ID] {
			return nil, nil, queueValidation("a group appears more than once in the layout")
		}
		seenGroups[group.ID] = true
		groupOrder = append(groupOrder, group.ID)
		groupID := group.ID
		if err := place(group.Queues, &groupID); err != nil {
			return nil, nil, err
		}
	}
	if err := place(input.Ungrouped, nil); err != nil {
		return nil, nil, err
	}
	return groupOrder, placements, nil
}

func (s *ItemApplicationService) planQueuePlacement(userID int, scope QueueScope, customQueues map[int]bool, ref QueueRef, groupID *int, position int) (repository.QueuePlacement, string, error) {
	placement := repository.QueuePlacement{GroupID: groupID, Position: position}
	if (ref.ID > 0) == (ref.Key != "") {
		return placement, "", queueValidation("each layout queue needs exactly one of id or key")
	}
	if ref.ID > 0 {
		if !customQueues[ref.ID] {
			return placement, "", queueValidation("layout names a queue outside this queue scope")
		}
		placement.QueueID = ref.ID
		return placement, "id:" + strconv.Itoa(ref.ID), nil
	}
	preset, ok := findBuiltinQueuePreset(ref.Key)
	if !ok {
		return placement, "", queueValidation("layout names an unknown built-in queue")
	}
	catalogPosition := builtinQueuePosition(preset.Key)
	createdBy := userID
	placement.Builtin = &models.Queue{
		WorkspaceID:  scope.WorkspaceID,
		CollectionID: scope.CollectionID,
		Name:         preset.Name,
		QLQuery:      preset.QL,
		BuiltinKey:   &preset.Key,
		Position:     catalogPosition,
		CreatedBy:    &createdBy,
	}
	placement.Virtual = groupID == nil && position == catalogPosition
	return placement, "key:" + preset.Key, nil
}

func applyQueueGroupInput(group *models.QueueGroup, input QueueGroupInput) error {
	if input.NameSet {
		name := strings.TrimSpace(input.Name)
		if name == "" {
			return queueValidation("name is required")
		}
		if utf8.RuneCountInString(name) > maxQueueNameLength {
			return queueValidation("name must be at most 120 characters")
		}
		group.Name = name
	}
	if input.DescriptionSet {
		description, err := normalizeQueueDescription(input.Description)
		if err != nil {
			return err
		}
		group.Description = description
	}
	if input.ColorSet {
		group.Color = nil
		if input.Color != nil {
			color := strings.TrimSpace(*input.Color)
			if color != "" {
				if !queueGroupColorPattern.MatchString(color) {
					return queueValidation("color must be a #rrggbb hex color")
				}
				group.Color = &color
			}
		}
	}
	return nil
}

func queueGroupViewFromModel(group *models.QueueGroup) QueueGroupView {
	view := QueueGroupView{ID: group.ID, Name: group.Name, Position: group.Position}
	if group.Description != nil {
		view.Description = *group.Description
	}
	if group.Color != nil {
		view.Color = *group.Color
	}
	return view
}
