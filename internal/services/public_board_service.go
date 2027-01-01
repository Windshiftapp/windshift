package services

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"windshift/internal/database"
	"windshift/internal/fileserve"
	"windshift/internal/models"
	"windshift/internal/repository"
)

const publicBoardItemLimit = 500

type PublicBoardService struct {
	boards      *repository.PublicBoardRepository
	configs     *repository.BoardConfigurationRepository
	items       *repository.ItemRepository
	labels      *repository.LabelRepository
	milestones  *repository.MilestoneAttachRepository
	crud        *ItemCRUDService
	scope       *PublicBoardScopeService
	permissions *PermissionService
	itemAccess  *ItemApplicationService
}

func NewPublicBoardService(db database.Database, permissions *PermissionService) *PublicBoardService {
	return &PublicBoardService{
		boards: repository.NewPublicBoardRepository(db), configs: repository.NewBoardConfigurationRepository(db),
		items: repository.NewItemRepository(db), labels: repository.NewLabelRepository(db),
		milestones: repository.NewMilestoneAttachRepository(db), crud: NewItemCRUDService(db).WithPermissionService(permissions),
		scope: NewPublicBoardScopeService(db, permissions), permissions: permissions,
	}
}

func (s *PublicBoardService) SetItemAccess(access *ItemApplicationService) {
	s.itemAccess = access
}

// PublicBoardRequest identifies a public slug or an admitted portal placement.
// StaffUserID restricts the projection to the internal viewer's permissions.
type PublicBoardRequest struct {
	Slug               string
	PortalCollectionID *int
	StaffUserID        *int
}

func (s *PublicBoardService) resolve(ctx context.Context, req PublicBoardRequest) (*repository.PublicBoardSource, []int, error) {
	source, err := s.boards.Source(ctx, req.Slug, req.PortalCollectionID)
	if err != nil {
		return nil, nil, err
	}
	ids, err := s.scope.ResolveWorkspaceIDs(source.Query)
	if errors.Is(err, ErrPublicBoardWorkspaceScopeRequired) || errors.Is(err, ErrPublicBoardWorkspaceNotFound) {
		return nil, nil, repository.ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if source.WorkspaceID != nil {
		ids = slices.DeleteFunc(ids, func(id int) bool { return id != *source.WorkspaceID })
	}
	return source, ids, nil
}

func (s *PublicBoardService) requireItem(ctx context.Context, req PublicBoardRequest, source *repository.PublicBoardSource, ids []int, itemID int) error {
	items, _, err := s.crud.ListWithQLContext(ctx, ListWithQLParams{
		CollectionID: source.ID, WorkspaceIDs: ids, Filters: ItemFilters{ItemID: &itemID},
		Pagination: PaginationParams{Limit: 1}, SortBy: "created_at",
	})
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return repository.ErrNotFound
	}
	config, err := s.configuration(ctx, source.ID)
	if err != nil {
		return err
	}
	if items[0].StatusID == nil {
		return repository.ErrNotFound
	}
	if _, visible := publicBoardStatusColumns(config)[*items[0].StatusID]; !visible {
		return repository.ErrNotFound
	}
	if req.StaffUserID != nil && (s.itemAccess == nil || s.itemAccess.RequireViewItem(ctx, *req.StaffUserID, itemID) != nil) {
		return repository.ErrNotFound
	}
	return nil
}

func (s *PublicBoardService) Item(ctx context.Context, req PublicBoardRequest, key, workspaceKey string, number int) (*models.PublicBoardItemResponse, error) {
	source, ids, err := s.resolve(ctx, req)
	if err != nil {
		return nil, err
	}
	item, err := s.items.FindPublicItemByKeyAndNumber(workspaceKey, number)
	if err != nil {
		return nil, err
	}
	if err := s.requireItem(ctx, req, source, ids, item.ID); err != nil {
		return nil, err
	}
	comments, err := s.boards.Comments(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	labels, err := s.labels.ListForItem(item.ID)
	if err != nil {
		return nil, err
	}
	return &models.PublicBoardItemResponse{
		Key: key, Title: item.Title, Description: item.Description,
		StatusName: item.StatusName, StatusColor: item.StatusColor,
		PriorityName: item.PriorityName, PriorityIcon: item.PriorityIcon, PriorityColor: item.PriorityColor,
		ItemTypeName: item.ItemTypeName, ItemTypeIcon: item.ItemTypeIcon, ItemTypeColor: item.ItemTypeColor,
		AssigneeName: item.AssigneeName, AssigneeAvatar: item.AssigneeAvatar,
		Labels: publicBoardLabels(labels), Comments: comments, CreatedAt: item.CreatedAt,
		DueDate: item.DueDate, StoryPoints: item.StoryPoints,
	}, nil
}

func (s *PublicBoardService) Attachment(ctx context.Context, req PublicBoardRequest, attachmentID int) (*repository.PublicBoardAttachment, error) {
	source, ids, err := s.resolve(ctx, req)
	if err != nil {
		return nil, repository.ErrNotFound
	}
	a, err := s.boards.Attachment(ctx, attachmentID)
	if err != nil || !strings.HasPrefix(a.MimeType, "image/") || !fileserve.IsInlineSafeMimeType(a.MimeType) {
		return nil, repository.ErrNotFound
	}
	if err := s.requireItem(ctx, req, source, ids, a.ItemID); err != nil {
		return nil, err
	}
	return a, nil
}

func (s *PublicBoardService) configuration(ctx context.Context, collectionID int) (*models.BoardConfiguration, error) {
	config, err := s.configs.GetByCollectionID(collectionID)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		config = &models.BoardConfiguration{}
	case err != nil:
		return nil, err
	default:
		config.Columns, err = s.configs.GetColumnsWithStatuses(config.ID)
		if err != nil {
			return nil, err
		}
	}
	if len(config.Columns) == 0 {
		config.Columns, err = s.boards.DefaultColumns(ctx)
		if err != nil {
			return nil, err
		}
	}
	return config, nil
}

func (s *PublicBoardService) Board(ctx context.Context, req PublicBoardRequest) (*models.PublicBoardResponse, error) {
	source, ids, err := s.resolve(ctx, req)
	if err != nil {
		return nil, err
	}
	if req.StaffUserID != nil {
		if s.permissions == nil {
			return nil, repository.ErrNotFound
		}
		accessible, err := s.permissions.AccessibleWorkspaceIDs(*req.StaffUserID)
		if err != nil {
			return nil, err
		}
		ids = slices.DeleteFunc(ids, func(id int) bool { return !slices.Contains(accessible, id) })
	}
	config, err := s.configuration(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	items, total, err := s.crud.ListWithQLContext(ctx, ListWithQLParams{
		CollectionID: source.ID, WorkspaceIDs: ids, Pagination: PaginationParams{Limit: publicBoardItemLimit}, SortBy: "created_at",
	})
	if err != nil {
		return nil, err
	}
	if source.Swimlanes && len(items) > 0 {
		if err := s.milestones.LoadForItemsContext(ctx, items); err != nil {
			return nil, err
		}
	}
	return projectPublicBoard(source, config, items, total), nil
}

func projectPublicBoard(source *repository.PublicBoardSource, config *models.BoardConfiguration, items []models.Item, total int) *models.PublicBoardResponse {
	resp := &models.PublicBoardResponse{
		Columns: make([]models.PublicBoardColumn, len(config.Columns)), Swimlanes: source.Swimlanes,
		TotalItems: total, LoadedItems: len(items), Truncated: total > len(items),
		ItemLimit: publicBoardItemLimit, UpdatedAt: source.UpdatedAt,
	}
	resp.Collection.Name = source.Name
	resp.Collection.Description = source.Description
	for _, field := range config.CardFields {
		if field.FieldType == "system" && publicBoardFieldAllowed(field.FieldIdentifier) {
			resp.CardFields = append(resp.CardFields, field)
		}
	}
	for i, col := range config.Columns {
		resp.Columns[i] = models.PublicBoardColumn{Name: col.Name, Color: col.Color, WIPLimit: col.WIPLimit, Items: []models.PublicBoardCard{}}
	}
	statusToColumn := publicBoardStatusColumns(config)
	byID := make(map[int]models.PublicBoardMilestone)
	for _, item := range items {
		if item.StatusID == nil {
			continue
		}
		idx, found := statusToColumn[*item.StatusID]
		if !found {
			continue
		}
		var milestones []int
		if source.Swimlanes {
			for _, m := range item.Milestones {
				milestones = append(milestones, m.ID)
				lane := models.PublicBoardMilestone{ID: m.ID, Name: m.Name, Status: m.Status, CategoryColor: m.CategoryColor}
				if m.TargetDate != nil {
					lane.TargetDate = *m.TargetDate
				}
				byID[m.ID] = lane
			}
		}
		card := models.PublicBoardCard{
			Key: item.WorkspaceKey + "-" + strconv.Itoa(item.WorkspaceItemNumber), Title: item.Title,
			PriorityName: item.PriorityName, PriorityIcon: item.PriorityIcon, PriorityColor: item.PriorityColor,
			AssigneeName: item.AssigneeName, AssigneeAvatar: item.AssigneeAvatar, StatusName: item.StatusName,
			ItemTypeName: item.ItemTypeName, StoryPoints: item.StoryPoints, MilestoneIDs: milestones,
			Labels: publicBoardLabels(item.Labels),
		}
		if item.DueDate != nil {
			card.DueDate = item.DueDate.Format("2006-01-02")
		}
		resp.Columns[idx].Items = append(resp.Columns[idx].Items, card)
	}
	for _, m := range byID {
		resp.Milestones = append(resp.Milestones, m)
	}
	sort.Slice(resp.Milestones, func(i, j int) bool {
		a, b := resp.Milestones[i], resp.Milestones[j]
		if (a.TargetDate == "") != (b.TargetDate == "") {
			return b.TargetDate == ""
		}
		if a.TargetDate != b.TargetDate {
			return a.TargetDate < b.TargetDate
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return resp
}

// publicBoardStatusColumns maps each status shown on the public board to its
// column index. Backlog statuses are excluded even when a column lists them, so
// the board projection and direct item reads share one visibility rule.
func publicBoardStatusColumns(config *models.BoardConfiguration) map[int]int {
	statusToColumn := make(map[int]int)
	for i, col := range config.Columns {
		for _, id := range col.StatusIDs {
			statusToColumn[id] = i
		}
	}
	for _, id := range config.BacklogStatusIDs {
		delete(statusToColumn, id)
	}
	return statusToColumn
}

func publicBoardLabels(labels []models.Label) []models.PublicBoardLabel {
	result := make([]models.PublicBoardLabel, 0, len(labels))
	for _, label := range labels {
		result = append(result, models.PublicBoardLabel{Name: label.Name, Color: label.Color})
	}
	return result
}
