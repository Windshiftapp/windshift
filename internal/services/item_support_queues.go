package services

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"windshift/internal/models"
	"windshift/internal/repository"
)

// QueueView is one resolved support queue: a virtual built-in preset or a
// persisted custom queue. ID is 0 for a built-in still using the catalog
// definition. Built-in queues carry Key; custom queues are addressed by ID.
type QueueView struct {
	ID          int     `json:"id"`
	Key         string  `json:"key,omitempty"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	QL          string  `json:"ql"`
	FilterState *string `json:"filter_state,omitempty"`
	Builtin     bool    `json:"builtin"`
	Position    int     `json:"position"`
	Count       int64   `json:"count"`
	// GroupID is the panel group holding the queue; null for an ungrouped
	// queue. GroupName repeats the group's name for readers that list
	// queues without their groups.
	GroupID   *int   `json:"group_id"`
	GroupName string `json:"group_name,omitempty"`
	// VisibleGroupIDs lists the user groups the queue is limited to; empty
	// means every reader of the scope sees it.
	VisibleGroupIDs []int `json:"visible_group_ids"`
	// Invalid marks a stored predicate the QL generator can no longer compile
	// (for example a pre-upgrade operator). The queue stays listed with a zero
	// count so its editor can repair it; it is never executed.
	Invalid bool `json:"invalid,omitempty"`
}

// QueueScope identifies where queues are stored: a collection or the
// workspace default view. CollectionID is nil for the workspace default.
type QueueScope struct {
	WorkspaceID  int
	CollectionID *int
}

// QueueInput is the mutable payload for creating or editing a custom queue.
// The Set flags distinguish an omitted field, which an edit keeps, from an
// explicit value or null.
type QueueInput struct {
	Name             string
	QL               string
	FilterState      *string
	DescriptionSet   bool
	Description      *string
	GroupSet         bool
	GroupID          *int
	VisibleGroupsSet bool
	VisibleGroupIDs  []int
}

// BuiltinQueueSettings changes how a built-in preset appears in a scope. A
// nil or unset field keeps the stored value.
type BuiltinQueueSettings struct {
	Hidden           *bool
	GroupSet         bool
	GroupID          *int
	VisibleGroupsSet bool
	VisibleGroupIDs  []int
}

// QueueValidationError reports a client-correctable queue write problem.
type QueueValidationError struct {
	Message string
}

func (e *QueueValidationError) Error() string { return e.Message }

func queueValidation(message string) error { return &QueueValidationError{Message: message} }

const (
	maxQueueNameLength        = 120
	maxQueueDescriptionLength = 500
)

// builtinQueuePreset is one virtual built-in queue. The CQL runs through the
// shared item-list pipeline, so queue counts and rows enforce workspace
// visibility identically to the items API. Keys are a stable product contract.
//
// Waiting means the ticket's SLA cycle is paused — the WI-584 pause rules fire
// exactly when support waits on the customer. Workspaces without SLA
// configuration therefore see an empty waiting queue rather than a wrong one.
type builtinQueuePreset struct {
	Key         string
	Name        string
	Description string
	QL          string
}

var builtinQueuePresets = []builtinQueuePreset{
	{
		Key:         "unassigned",
		Name:        "Unassigned",
		Description: "Open tickets with no team and no assignee — the routing fallback",
		QL:          `assignee IS NULL AND team IS NULL AND statusCompleted = false`,
	},
	{
		Key:         "team-owned",
		Name:        "Team-owned",
		Description: "Open tickets a team owns that no agent has picked up",
		QL:          `team IS NOT NULL AND assignee IS NULL AND statusCompleted = false`,
	},
	{
		Key:         "assigned-to-me",
		Name:        "Assigned to me",
		Description: "Open tickets assigned to the current agent",
		QL:          `assignee = currentUser() AND statusCompleted = false`,
	},
	{
		Key:         "waiting",
		Name:        "Waiting",
		Description: "Open tickets whose SLA is paused — support waits on the customer",
		QL:          `slaPaused = true AND statusCompleted = false`,
	},
	{
		Key:         "overdue",
		Name:        "Overdue",
		Description: "Open tickets past their due date",
		QL:          `dueDate < startofday() AND statusCompleted = false`,
	},
	{
		Key:         "recently-updated",
		Name:        "Recently updated",
		Description: "Open tickets with activity in the last 24 hours",
		QL:          `updatedAt > -1d AND statusCompleted = false`,
	},
	{
		Key:         "sla-at-risk",
		Name:        "SLA at risk",
		Description: "Open tickets whose running SLA deadline is within 2 days or already passed",
		QL:          `slaRunning = true AND slaDeadline <= 2d`,
	},
}

// ResolveWorkspaceIDByKey maps a workspace key to its numeric id. It exists so
// the queue routes can keep the workspace-key addressing the queue view has
// always used.
func (s *ItemApplicationService) ResolveWorkspaceIDByKey(key string) (int, error) {
	id, err := repository.NewWorkspaceRepository(s.db).FindIDByKey(strings.TrimSpace(key))
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ListQueues resolves the queue catalog the user may see in a scope, in panel
// order, each with a live count. Queues limited to user groups the reader is
// not in are left out unless the reader manages the scope's queues.
// collectionID nil selects the workspace default view.
func (s *ItemApplicationService) ListQueues(ctx context.Context, userID, workspaceID int, collectionID *int) ([]QueueView, error) {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeQueueRead(userID, scope); err != nil {
		return nil, err
	}
	layout, err := s.resolveQueueLayout(ctx, userID, scope, false)
	if err != nil {
		return nil, err
	}
	return layout.Queues, nil
}

// CreateQueue adds a custom queue to a scope and returns the new queue.
func (s *ItemApplicationService) CreateQueue(ctx context.Context, actor AuditActor, workspaceID int, collectionID *int, input QueueInput) (*QueueView, error) {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeQueueWrite(actor.UserID, scope); err != nil {
		return nil, err
	}
	name, ql, filterState, err := s.validateQueueInput(ctx, actor.UserID, input)
	if err != nil {
		return nil, err
	}
	description, err := normalizeQueueDescription(input.Description)
	if err != nil {
		return nil, err
	}
	if err := s.validateQueueGroupRef(scope, input.GroupID); err != nil {
		return nil, err
	}
	visible, err := s.validateVisibleGroupIDs(input.VisibleGroupIDs)
	if err != nil {
		return nil, err
	}
	repo := repository.NewQueueRepository(s.db)
	position, err := repo.NextPosition(scope.WorkspaceID, scope.CollectionID)
	if err != nil {
		return nil, err
	}
	createdBy := actor.UserID
	created, err := repo.Create(&models.Queue{
		WorkspaceID:  scope.WorkspaceID,
		CollectionID: scope.CollectionID,
		Name:         name,
		QLQuery:      ql,
		FilterState:  filterState,
		Position:     position,
		CreatedBy:    &createdBy,
		GroupID:      input.GroupID,
		Description:  description,
	}, visible)
	if err != nil {
		return nil, err
	}
	return queueViewFromModel(created, visible), nil
}

// UpdateQueue rewrites a custom queue's mutable fields. Description, group
// and visibility change only when the input sets them.
func (s *ItemApplicationService) UpdateQueue(ctx context.Context, actor AuditActor, queueID int, input QueueInput) (*QueueView, error) {
	repo := repository.NewQueueRepository(s.db)
	queue, err := repo.GetByID(queueID)
	if err != nil {
		return nil, err
	}
	if queue.BuiltinKey != nil {
		return nil, queueValidation("built-in queues cannot be edited")
	}
	scope := QueueScope{WorkspaceID: queue.WorkspaceID, CollectionID: queue.CollectionID}
	if err := s.authorizeQueueWrite(actor.UserID, scope); err != nil {
		return nil, err
	}
	name, ql, filterState, err := s.validateQueueInput(ctx, actor.UserID, input)
	if err != nil {
		return nil, err
	}
	queue.Name = name
	queue.QLQuery = ql
	queue.FilterState = filterState
	if input.DescriptionSet {
		if queue.Description, err = normalizeQueueDescription(input.Description); err != nil {
			return nil, err
		}
	}
	if input.GroupSet {
		if err := s.validateQueueGroupRef(scope, input.GroupID); err != nil {
			return nil, err
		}
		queue.GroupID = input.GroupID
	}
	var visible *[]int
	if input.VisibleGroupsSet {
		ids, err := s.validateVisibleGroupIDs(input.VisibleGroupIDs)
		if err != nil {
			return nil, err
		}
		visible = &ids
	}
	if err := repo.Update(queue, visible); err != nil {
		return nil, err
	}
	current, err := repo.ListVisibleGroupIDs([]int{queue.ID})
	if err != nil {
		return nil, err
	}
	return queueViewFromModel(queue, current[queue.ID]), nil
}

// DeleteQueue removes a custom queue.
func (s *ItemApplicationService) DeleteQueue(actor AuditActor, queueID int) error {
	repo := repository.NewQueueRepository(s.db)
	queue, err := repo.GetByID(queueID)
	if err != nil {
		return err
	}
	if queue.BuiltinKey != nil {
		return queueValidation("built-in queues cannot be deleted")
	}
	if err := s.authorizeQueueWrite(actor.UserID, QueueScope{WorkspaceID: queue.WorkspaceID, CollectionID: queue.CollectionID}); err != nil {
		return err
	}
	return repo.Delete(queueID)
}

// SetBuiltinQueueHidden hides or restores a built-in preset for a scope.
func (s *ItemApplicationService) SetBuiltinQueueHidden(actor AuditActor, workspaceID int, collectionID *int, builtinKey string, hidden bool) error {
	return s.UpdateBuiltinQueue(actor, workspaceID, collectionID, builtinKey, BuiltinQueueSettings{Hidden: &hidden})
}

// UpdateBuiltinQueue hides, restores, groups or restricts a built-in preset
// for a scope. The preset itself stays virtual; only its override row is
// persisted, and restoring a hidden preset keeps its group and visibility.
func (s *ItemApplicationService) UpdateBuiltinQueue(actor AuditActor, workspaceID int, collectionID *int, builtinKey string, settings BuiltinQueueSettings) error {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return err
	}
	if err := s.authorizeQueueWrite(actor.UserID, scope); err != nil {
		return err
	}
	preset, ok := findBuiltinQueuePreset(builtinKey)
	if !ok {
		return repository.ErrNotFound
	}
	if settings.Hidden == nil && !settings.GroupSet && !settings.VisibleGroupsSet {
		return queueValidation("hidden, group_id or visible_group_ids is required")
	}
	change := repository.BuiltinOverrideChange{Hidden: settings.Hidden, GroupSet: settings.GroupSet, GroupID: settings.GroupID}
	if settings.GroupSet {
		if err := s.validateQueueGroupRef(scope, settings.GroupID); err != nil {
			return err
		}
	}
	if settings.VisibleGroupsSet {
		if change.VisibleGroupIDs, err = s.validateVisibleGroupIDs(settings.VisibleGroupIDs); err != nil {
			return err
		}
		change.VisibleGroupsSet = true
	}
	createdBy := actor.UserID
	err = repository.NewQueueRepository(s.db).SaveBuiltinOverride(&models.Queue{
		WorkspaceID:  scope.WorkspaceID,
		CollectionID: scope.CollectionID,
		Name:         preset.Name,
		QLQuery:      preset.QL,
		BuiltinKey:   &preset.Key,
		Position:     builtinQueuePosition(preset.Key),
		CreatedBy:    &createdBy,
	}, change)
	if errors.Is(err, repository.ErrDuplicateEntry) {
		return nil
	}
	return err
}

// ReorderQueues assigns positions to custom queue ids within the scope.
func (s *ItemApplicationService) ReorderQueues(actor AuditActor, workspaceID int, collectionID *int, ids []int) error {
	scope, err := s.queueScope(workspaceID, collectionID)
	if err != nil {
		return err
	}
	if err := s.authorizeQueueWrite(actor.UserID, scope); err != nil {
		return err
	}
	if len(ids) == 0 {
		return queueValidation("ids is required")
	}
	return repository.NewQueueRepository(s.db).Reorder(scope.WorkspaceID, scope.CollectionID, ids)
}

// resolveQueueLayout builds the scope's panel for one reader: the groups and
// the queues the reader may see, in panel order, with counts. withTotals adds
// each group's distinct-ticket total.
func (s *ItemApplicationService) resolveQueueLayout(ctx context.Context, userID int, scope QueueScope, withTotals bool) (*QueueLayoutView, error) {
	queueRepo := repository.NewQueueRepository(s.db)
	rows, err := queueRepo.ListByScope(scope.WorkspaceID, scope.CollectionID)
	if err != nil {
		return nil, err
	}
	groups, err := repository.NewQueueGroupRepository(s.db).ListByScope(scope.WorkspaceID, scope.CollectionID)
	if err != nil {
		return nil, err
	}
	canManage, err := s.canManageQueues(userID, scope)
	if err != nil {
		return nil, err
	}

	hidden := make(map[string]bool)
	overrides := make(map[string]models.Queue)
	custom := make([]models.Queue, 0, len(rows))
	rowIDs := make([]int, 0, len(rows))
	for _, row := range rows {
		if row.IsHidden {
			if row.BuiltinKey != nil {
				hidden[*row.BuiltinKey] = true
			}
			continue
		}
		rowIDs = append(rowIDs, row.ID)
		if row.BuiltinKey != nil {
			overrides[*row.BuiltinKey] = row
			continue
		}
		custom = append(custom, row)
	}
	visibility, err := queueRepo.ListVisibleGroupIDs(rowIDs)
	if err != nil {
		return nil, err
	}
	readerGroups, err := s.queueReaderGroups(userID, canManage, visibility)
	if err != nil {
		return nil, err
	}

	groupOrder := make(map[int]int, len(groups))
	groupNames := make(map[int]string, len(groups))
	for i, group := range groups {
		groupOrder[group.ID] = i
		groupNames[group.ID] = group.Name
	}
	views := make([]QueueView, 0, len(builtinQueuePresets)+len(custom))
	add := func(view QueueView, groupID *int) {
		if groupID != nil {
			if name, ok := groupNames[*groupID]; ok {
				view.GroupID = groupID
				view.GroupName = name
			}
		}
		if view.VisibleGroupIDs == nil {
			view.VisibleGroupIDs = []int{}
		}
		if !canManage && !queueVisibleToGroups(view.VisibleGroupIDs, readerGroups) {
			return
		}
		views = append(views, view)
	}
	for i, preset := range builtinQueuePresets {
		if hidden[preset.Key] {
			continue
		}
		view := QueueView{
			Key:         preset.Key,
			Name:        preset.Name,
			Description: preset.Description,
			QL:          preset.QL,
			Builtin:     true,
			Position:    i,
		}
		var groupID *int
		if override, ok := overrides[preset.Key]; ok {
			view.ID = override.ID
			view.Name = override.Name
			view.QL = override.QLQuery
			view.FilterState = override.FilterState
			view.Position = override.Position
			view.VisibleGroupIDs = visibility[override.ID]
			groupID = override.GroupID
		}
		add(view, groupID)
	}
	for _, row := range custom {
		view := *queueViewFromModel(&row, visibility[row.ID])
		view.GroupID = nil
		add(view, row.GroupID)
	}
	sortQueueViews(views, groupOrder)

	layout := &QueueLayoutView{
		Groups:         make([]QueueGroupView, 0, len(groups)),
		Queues:         views,
		CanManage:      canManage,
		HiddenBuiltins: []HiddenBuiltinQueue{},
	}
	if canManage {
		for _, preset := range builtinQueuePresets {
			if hidden[preset.Key] {
				layout.HiddenBuiltins = append(layout.HiddenBuiltins, HiddenBuiltinQueue{Key: preset.Key, Name: preset.Name})
			}
		}
	}
	memberCount := make(map[int]int, len(groups))
	for _, view := range views {
		if view.GroupID != nil {
			memberCount[*view.GroupID]++
		}
	}
	for _, group := range groups {
		if !canManage && memberCount[group.ID] == 0 {
			continue
		}
		layout.Groups = append(layout.Groups, queueGroupViewFromModel(&group))
	}
	if err := s.fillQueueCounts(ctx, userID, scope, layout, withTotals); err != nil {
		return nil, err
	}
	return layout, nil
}

// queueReaderGroups loads the reader's active user groups only when the
// filter needs them: a manager sees every queue and an unrestricted scope
// needs no lookup.
func (s *ItemApplicationService) queueReaderGroups(userID int, canManage bool, visibility map[int][]int) ([]int, error) {
	if canManage || len(visibility) == 0 {
		return nil, nil
	}
	return repository.NewGroupRepository(s.db).ListActiveIDsForUser(userID)
}

func queueVisibleToGroups(visibleGroupIDs, readerGroups []int) bool {
	if len(visibleGroupIDs) == 0 {
		return true
	}
	for _, id := range visibleGroupIDs {
		if slices.Contains(readerGroups, id) {
			return true
		}
	}
	return false
}

// sortQueueViews puts views in panel order: ungrouped built-in presets first,
// then each group in its order, then ungrouped custom queues. Inside a
// section, queues follow their position.
func sortQueueViews(views []QueueView, groupOrder map[int]int) {
	section := func(view QueueView) int {
		if view.GroupID != nil {
			return 1 + groupOrder[*view.GroupID]
		}
		if view.Builtin {
			return 0
		}
		return 1 + len(groupOrder)
	}
	sort.SliceStable(views, func(i, j int) bool {
		si, sj := section(views[i]), section(views[j])
		if si != sj {
			return si < sj
		}
		return views[i].Position < views[j].Position
	})
}

// fillQueueCounts evaluates every visible queue, and with withTotals each
// group's distinct-ticket total, in one batched COUNT statement. A group
// total counts the OR of its queues' predicates, because one ticket often
// matches several queues of the same group. Collection counts use the same
// saved CQL and accessible workspace scope as the item list shown when a
// member opens the queue.
func (s *ItemApplicationService) fillQueueCounts(ctx context.Context, userID int, scope QueueScope, layout *QueueLayoutView, withTotals bool) error {
	views := layout.Queues
	workspaceIDs := []int{scope.WorkspaceID}
	collectionID := 0
	if scope.CollectionID != nil {
		collectionID = *scope.CollectionID
		ids, err := s.perm.AccessibleWorkspaceIDs(userID)
		if err != nil {
			return err
		}
		workspaceIDs = ids
	}
	if len(workspaceIDs) == 0 {
		for i := range views {
			views[i].Count = 0
		}
		return nil
	}

	queries := make([]repository.QueueCountQuery, 0, len(views)+len(layout.Groups))
	groupFilters := make(map[int][]resolvedItemListQL)
	for i := range views {
		resolved, err := s.crud.resolveItemListQLContext(ctx, "", collectionID, views[i].QL, userID, workspaceIDs)
		if err != nil {
			// Only a predicate the QL layer rejects is repairable. Storage or
			// context failures are real errors, not a reason to tell the user
			// to repair a valid filter.
			if !errors.Is(err, ErrQLQuery) {
				return err
			}
			views[i].Invalid = true
			views[i].Count = 0
			continue
		}
		queries = append(queries, repository.QueueCountQuery{
			Key:     strconv.Itoa(i),
			Filters: repository.ItemFilters{QLQuery: resolved.sql, QLArgs: resolved.args},
		})
		if withTotals && views[i].GroupID != nil {
			groupFilters[*views[i].GroupID] = append(groupFilters[*views[i].GroupID], resolved)
		}
	}
	for _, group := range layout.Groups {
		if filters := groupFilters[group.ID]; len(filters) > 0 {
			queries = append(queries, repository.QueueCountQuery{
				Key:     "group:" + strconv.Itoa(group.ID),
				Filters: anyOfQueueFilters(filters),
			})
		}
	}
	counts, err := s.crud.repo.CountQLQueries(ctx, workspaceIDs, queries)
	if err != nil {
		return err
	}
	for i := range views {
		views[i].Count = counts[strconv.Itoa(i)]
	}
	for i := range layout.Groups {
		layout.Groups[i].Total = counts["group:"+strconv.Itoa(layout.Groups[i].ID)]
	}
	return nil
}

// anyOfQueueFilters joins resolved queue predicates with OR. An empty
// predicate matches every item, so it makes the whole union unfiltered.
func anyOfQueueFilters(filters []resolvedItemListQL) repository.ItemFilters {
	parts := make([]string, 0, len(filters))
	args := make([]any, 0)
	for _, filter := range filters {
		if strings.TrimSpace(filter.sql) == "" {
			return repository.ItemFilters{}
		}
		parts = append(parts, "("+filter.sql+")")
		args = append(args, filter.args...)
	}
	return repository.ItemFilters{QLQuery: strings.Join(parts, " OR "), QLArgs: args}
}

// queueScope resolves a workspace id plus optional collection id into a
// storage scope. A collection scope is identified by the collection alone;
// its workspace is carried when it has one, and a collection that spans
// workspaces is a valid scope.
func (s *ItemApplicationService) queueScope(workspaceID int, collectionID *int) (QueueScope, error) {
	if collectionID == nil {
		if workspaceID <= 0 {
			return QueueScope{}, queueValidation("workspace is required")
		}
		return QueueScope{WorkspaceID: workspaceID}, nil
	}
	collection, err := repository.NewCollectionRepository(s.db).GetByID(*collectionID)
	if err != nil {
		return QueueScope{}, err
	}
	scope := QueueScope{CollectionID: collectionID}
	if collection.WorkspaceID != nil {
		scope.WorkspaceID = *collection.WorkspaceID
	}
	return scope, nil
}

// sameScope reports whether a stored row's scope columns name this scope.
func (scope QueueScope) sameScope(workspaceID int, collectionID *int) bool {
	if scope.CollectionID != nil {
		return collectionID != nil && *collectionID == *scope.CollectionID
	}
	return collectionID == nil && workspaceID == scope.WorkspaceID
}

// authorizeQueueRead mirrors the collection read rule: a private collection is
// creator-only, and a collection bound to a workspace additionally requires
// item.view there. A collection that spans workspaces has no single workspace
// to check.
func (s *ItemApplicationService) authorizeQueueRead(userID int, scope QueueScope) error {
	if scope.CollectionID == nil {
		allowed, err := s.perm.HasWorkspacePermission(userID, scope.WorkspaceID, models.PermissionItemView)
		if err != nil {
			return err
		}
		if !allowed {
			return repository.ErrNotFound
		}
		return nil
	}
	collection, err := repository.NewCollectionRepository(s.db).GetByID(*scope.CollectionID)
	if err != nil {
		return err
	}
	if collection.IsPrivate && (collection.CreatedBy == nil || *collection.CreatedBy != userID) {
		return repository.ErrNotFound
	}
	if collection.WorkspaceID != nil {
		allowed, err := s.perm.HasWorkspacePermission(userID, *collection.WorkspaceID, models.PermissionItemView)
		if err != nil {
			return err
		}
		if !allowed {
			return repository.ErrNotFound
		}
	}
	return nil
}

// authorizeQueueWrite keeps the collection owner as the only author, with the
// workspace item.view check retained when the collection is bound to one. The
// workspace default view remains admin-only.
func (s *ItemApplicationService) authorizeQueueWrite(userID int, scope QueueScope) error {
	if scope.CollectionID == nil {
		allowed, err := s.perm.HasWorkspacePermission(userID, scope.WorkspaceID, models.PermissionWorkspaceAdmin)
		if err != nil {
			return err
		}
		if !allowed {
			return repository.ErrNotFound
		}
		return nil
	}
	collection, err := repository.NewCollectionRepository(s.db).GetByID(*scope.CollectionID)
	if err != nil {
		return err
	}
	if collection.CreatedBy == nil || *collection.CreatedBy != userID {
		return repository.ErrNotFound
	}
	if collection.WorkspaceID != nil {
		allowed, err := s.perm.HasWorkspacePermission(userID, *collection.WorkspaceID, models.PermissionItemView)
		if err != nil {
			return err
		}
		if !allowed {
			return repository.ErrNotFound
		}
	}
	return nil
}

// canManageQueues reports whether the user passes authorizeQueueWrite for the
// scope. Managers see every queue and group regardless of visibility.
func (s *ItemApplicationService) canManageQueues(userID int, scope QueueScope) (bool, error) {
	err := s.authorizeQueueWrite(userID, scope)
	if errors.Is(err, repository.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *ItemApplicationService) validateQueueInput(ctx context.Context, userID int, input QueueInput) (name, ql string, filterState *string, err error) {
	name = strings.TrimSpace(input.Name)
	if name == "" {
		return "", "", nil, queueValidation("name is required")
	}
	if len(name) > maxQueueNameLength {
		return "", "", nil, queueValidation("name must be at most 120 characters")
	}
	ql = strings.TrimSpace(input.QL)
	if ql == "" {
		return "", "", nil, queueValidation("ql_query is required")
	}
	if _, qlErr := s.crud.resolveItemListQLContext(ctx, ql, 0, "", userID, nil); qlErr != nil {
		return "", "", nil, queueValidation("ql_query is invalid: " + qlErr.Error())
	}
	filterState = input.FilterState
	if filterState != nil && strings.TrimSpace(*filterState) == "" {
		filterState = nil
	}
	return name, ql, filterState, nil
}

func normalizeQueueDescription(description *string) (*string, error) {
	if description == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*description)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > maxQueueDescriptionLength {
		return nil, queueValidation("description must be at most 500 characters")
	}
	return &trimmed, nil
}

// validateQueueGroupRef accepts nil (ungrouped) or a group of the same scope.
func (s *ItemApplicationService) validateQueueGroupRef(scope QueueScope, groupID *int) error {
	if groupID == nil {
		return nil
	}
	group, err := repository.NewQueueGroupRepository(s.db).GetByID(*groupID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && !scope.sameScope(group.WorkspaceID, group.CollectionID) {
		return queueValidation("group_id must name a queue group of the same scope")
	}
	return err
}

// validateVisibleGroupIDs deduplicates the ids and checks that every one is
// an existing user group.
func (s *ItemApplicationService) validateVisibleGroupIDs(ids []int) ([]int, error) {
	unique := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, queueValidation("visible_group_ids must contain positive group ids")
		}
		if !slices.Contains(unique, id) {
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return unique, nil
	}
	count, err := repository.NewGroupRepository(s.db).CountExisting(unique)
	if err != nil {
		return nil, err
	}
	if count != len(unique) {
		return nil, queueValidation("visible_group_ids contains an unknown group")
	}
	slices.Sort(unique)
	return unique, nil
}

func queueViewFromModel(queue *models.Queue, visibleGroupIDs []int) *QueueView {
	view := &QueueView{
		ID:              queue.ID,
		Name:            queue.Name,
		QL:              queue.QLQuery,
		FilterState:     queue.FilterState,
		Position:        queue.Position,
		GroupID:         queue.GroupID,
		VisibleGroupIDs: visibleGroupIDs,
	}
	if queue.Description != nil {
		view.Description = *queue.Description
	}
	if view.VisibleGroupIDs == nil {
		view.VisibleGroupIDs = []int{}
	}
	return view
}

func findBuiltinQueuePreset(key string) (builtinQueuePreset, bool) {
	for _, preset := range builtinQueuePresets {
		if preset.Key == key {
			return preset, true
		}
	}
	return builtinQueuePreset{}, false
}

func builtinQueuePosition(key string) int {
	for i, preset := range builtinQueuePresets {
		if preset.Key == key {
			return i
		}
	}
	return 0
}
