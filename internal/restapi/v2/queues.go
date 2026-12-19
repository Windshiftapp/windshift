package v2

import (
	"errors"
	"net/http"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
)

// registerQueueRoutes publishes scope-aware support queues. Queues live on a
// collection or on the workspace default view, optionally inside one level
// of queue groups; built-in presets are virtual and only their override row
// is persisted. Reads require item view; writes require collection write
// scope and the service's own scope gate.
func registerQueueRoutes(builder *routeBuilder, app *services.ItemApplicationService) {
	const workspaceQueues = "/workspaces/{workspace_key}/queues"
	const workspaceBuiltin = workspaceQueues + "/builtins/{builtin_key}"
	const workspaceGroups = "/workspaces/{workspace_key}/queue-groups"
	const collectionQueues = "/collections/{collection_id}/queues"
	const collectionBuiltin = collectionQueues + "/builtins/{builtin_key}"
	const collectionGroups = "/collections/{collection_id}/queue-groups"
	const queue = "/queues/{queue_id}"
	const queueGroup = "/queue-groups/{group_id}"

	builder.Read(workspaceQueues, AuthAuthenticated, []string{"items:read"}, listWorkspaceQueues(app))
	builder.JSON(http.MethodPost, workspaceQueues, http.StatusCreated, false, AuthAuthenticated, []string{"collections:write"}, createWorkspaceQueue(app))
	builder.JSON(http.MethodPut, workspaceQueues+"/order", http.StatusOK, false, AuthAuthenticated, []string{"collections:write"}, reorderWorkspaceQueues(app))
	builder.JSON(http.MethodPut, workspaceBuiltin, http.StatusOK, false, AuthAuthenticated, []string{"collections:write"}, setWorkspaceBuiltin(app))
	builder.Read(workspaceQueues+"/layout", AuthAuthenticated, []string{"items:read"}, getWorkspaceQueueLayout(app))
	builder.JSON(http.MethodPut, workspaceQueues+"/layout", http.StatusOK, false, AuthAuthenticated, []string{"collections:write"}, saveWorkspaceQueueLayout(app))
	builder.JSON(http.MethodPost, workspaceGroups, http.StatusCreated, false, AuthAuthenticated, []string{"collections:write"}, createWorkspaceQueueGroup(app))

	builder.Read(collectionQueues, AuthAuthenticated, []string{"items:read"}, listCollectionQueues(app))
	builder.JSON(http.MethodPost, collectionQueues, http.StatusCreated, false, AuthAuthenticated, []string{"collections:write"}, createCollectionQueue(app))
	builder.JSON(http.MethodPut, collectionQueues+"/order", http.StatusOK, false, AuthAuthenticated, []string{"collections:write"}, reorderCollectionQueues(app))
	builder.JSON(http.MethodPut, collectionBuiltin, http.StatusOK, false, AuthAuthenticated, []string{"collections:write"}, setCollectionBuiltin(app))
	builder.Read(collectionQueues+"/layout", AuthAuthenticated, []string{"items:read"}, getCollectionQueueLayout(app))
	builder.JSON(http.MethodPut, collectionQueues+"/layout", http.StatusOK, false, AuthAuthenticated, []string{"collections:write"}, saveCollectionQueueLayout(app))
	builder.JSON(http.MethodPost, collectionGroups, http.StatusCreated, false, AuthAuthenticated, []string{"collections:write"}, createCollectionQueueGroup(app))

	builder.JSON(http.MethodPatch, queue, http.StatusOK, true, AuthAuthenticated, []string{"collections:write"}, updateQueue(app))
	builder.Command(http.MethodDelete, queue, AuthAuthenticated, []string{"collections:write"}, deleteQueue(app))
	builder.JSON(http.MethodPatch, queueGroup, http.StatusOK, true, AuthAuthenticated, []string{"collections:write"}, updateQueueGroup(app))
	builder.Command(http.MethodDelete, queueGroup, AuthAuthenticated, []string{"collections:write"}, deleteQueueGroup(app))
}

// queueWriteRequest creates or edits a custom queue. On an edit, an omitted
// description, group_id or visible_group_ids keeps the stored value; null
// clears it.
type queueWriteRequest struct {
	Name            string           `json:"name"`
	QLQuery         string           `json:"ql_query"`
	FilterState     *string          `json:"filter_state"`
	Description     Optional[string] `json:"description"`
	GroupID         Optional[int]    `json:"group_id"`
	VisibleGroupIDs Optional[[]int]  `json:"visible_group_ids"`
}

type queueOrderRequest struct {
	IDs []int `json:"ids"`
}

// builtinQueueRequest changes a built-in preset in one scope. Omitted fields
// keep their stored value.
type builtinQueueRequest struct {
	Hidden          *bool           `json:"hidden"`
	GroupID         Optional[int]   `json:"group_id"`
	VisibleGroupIDs Optional[[]int] `json:"visible_group_ids"`
}

// queueGroupWriteRequest creates or edits a queue group. On an edit, omitted
// fields keep their stored value; null clears description or color.
type queueGroupWriteRequest struct {
	Name        Optional[string] `json:"name"`
	Description Optional[string] `json:"description"`
	Color       Optional[string] `json:"color"`
}

// queueLayoutRef names one queue of a layout: a custom queue by id or a
// built-in preset by key.
type queueLayoutRef struct {
	ID  int    `json:"id,omitempty"`
	Key string `json:"key,omitempty"`
}

type queueLayoutGroup struct {
	ID     int              `json:"id"`
	Queues []queueLayoutRef `json:"queues"`
}

// queueLayoutRequest is the shared panel order of a scope: groups in order
// with their queues, then the ungrouped queues. Groups and queues left out
// keep their place.
type queueLayoutRequest struct {
	Groups    []queueLayoutGroup `json:"groups"`
	Ungrouped []queueLayoutRef   `json:"ungrouped"`
}

func listWorkspaceQueues(app *services.ItemApplicationService) readOperation[[]services.QueueView] {
	return func(r *http.Request) ([]services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return nil, err
		}
		queues, err := app.ListQueues(r.Context(), user.ID, workspaceID, nil)
		if err != nil {
			return nil, queueError(err)
		}
		return queues, nil
	}
}

func listCollectionQueues(app *services.ItemApplicationService) readOperation[[]services.QueueView] {
	return func(r *http.Request) ([]services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return nil, err
		}
		queues, err := app.ListQueues(r.Context(), user.ID, 0, &collectionID)
		if err != nil {
			return nil, queueError(err)
		}
		return queues, nil
	}
}

func createWorkspaceQueue(app *services.ItemApplicationService) jsonOperation[queueWriteRequest, services.QueueView] {
	return func(r *http.Request, input queueWriteRequest) (services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueView{}, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return services.QueueView{}, err
		}
		return createQueue(r, app, user, workspaceID, nil, input)
	}
}

func createCollectionQueue(app *services.ItemApplicationService) jsonOperation[queueWriteRequest, services.QueueView] {
	return func(r *http.Request, input queueWriteRequest) (services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueView{}, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return services.QueueView{}, err
		}
		return createQueue(r, app, user, 0, &collectionID, input)
	}
}

func createQueue(r *http.Request, app *services.ItemApplicationService, user *models.User, workspaceID int, collectionID *int, input queueWriteRequest) (services.QueueView, error) {
	view, err := app.CreateQueue(r.Context(), auditActor(r, user), workspaceID, collectionID, queueInput(input))
	if err != nil {
		return services.QueueView{}, queueError(err)
	}
	return *view, nil
}

func queueInput(input queueWriteRequest) services.QueueInput {
	result := services.QueueInput{
		Name:             input.Name,
		QL:               input.QLQuery,
		FilterState:      input.FilterState,
		DescriptionSet:   input.Description.Set,
		Description:      optionalNullableValue(input.Description),
		GroupSet:         input.GroupID.Set,
		GroupID:          optionalNullableValue(input.GroupID),
		VisibleGroupsSet: input.VisibleGroupIDs.Set,
	}
	if input.VisibleGroupIDs.Set && !input.VisibleGroupIDs.Null {
		result.VisibleGroupIDs = input.VisibleGroupIDs.Value
	}
	return result
}

func reorderWorkspaceQueues(app *services.ItemApplicationService) jsonOperation[queueOrderRequest, []services.QueueView] {
	return func(r *http.Request, input queueOrderRequest) ([]services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return nil, err
		}
		if err := app.ReorderQueues(auditActor(r, user), workspaceID, nil, input.IDs); err != nil {
			return nil, queueError(err)
		}
		queues, err := app.ListQueues(r.Context(), user.ID, workspaceID, nil)
		if err != nil {
			return nil, queueError(err)
		}
		return queues, nil
	}
}

func reorderCollectionQueues(app *services.ItemApplicationService) jsonOperation[queueOrderRequest, []services.QueueView] {
	return func(r *http.Request, input queueOrderRequest) ([]services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return nil, err
		}
		if err := app.ReorderQueues(auditActor(r, user), 0, &collectionID, input.IDs); err != nil {
			return nil, queueError(err)
		}
		queues, err := app.ListQueues(r.Context(), user.ID, 0, &collectionID)
		if err != nil {
			return nil, queueError(err)
		}
		return queues, nil
	}
}

func setWorkspaceBuiltin(app *services.ItemApplicationService) jsonOperation[builtinQueueRequest, []services.QueueView] {
	return func(r *http.Request, input builtinQueueRequest) ([]services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return nil, err
		}
		return setBuiltin(r, app, user, workspaceID, nil, input)
	}
}

func setCollectionBuiltin(app *services.ItemApplicationService) jsonOperation[builtinQueueRequest, []services.QueueView] {
	return func(r *http.Request, input builtinQueueRequest) ([]services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return nil, err
		}
		return setBuiltin(r, app, user, 0, &collectionID, input)
	}
}

func setBuiltin(r *http.Request, app *services.ItemApplicationService, user *models.User, workspaceID int, collectionID *int, input builtinQueueRequest) ([]services.QueueView, error) {
	settings := services.BuiltinQueueSettings{
		Hidden:           input.Hidden,
		GroupSet:         input.GroupID.Set,
		GroupID:          optionalNullableValue(input.GroupID),
		VisibleGroupsSet: input.VisibleGroupIDs.Set,
	}
	if input.VisibleGroupIDs.Set && !input.VisibleGroupIDs.Null {
		settings.VisibleGroupIDs = input.VisibleGroupIDs.Value
	}
	if err := app.UpdateBuiltinQueue(auditActor(r, user), workspaceID, collectionID, r.PathValue("builtin_key"), settings); err != nil {
		return nil, queueError(err)
	}
	queues, err := app.ListQueues(r.Context(), user.ID, workspaceID, collectionID)
	if err != nil {
		return nil, queueError(err)
	}
	return queues, nil
}

func updateQueue(app *services.ItemApplicationService) jsonOperation[queueWriteRequest, services.QueueView] {
	return func(r *http.Request, input queueWriteRequest) (services.QueueView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueView{}, err
		}
		queueID, err := pathID(r, "queue_id")
		if err != nil {
			return services.QueueView{}, err
		}
		view, err := app.UpdateQueue(r.Context(), auditActor(r, user), queueID, queueInput(input))
		if err != nil {
			return services.QueueView{}, queueError(err)
		}
		return *view, nil
	}
}

func deleteQueue(app *services.ItemApplicationService) commandOperation {
	return func(r *http.Request) error {
		user, err := principal(r)
		if err != nil {
			return err
		}
		queueID, err := pathID(r, "queue_id")
		if err != nil {
			return err
		}
		return queueError(app.DeleteQueue(auditActor(r, user), queueID))
	}
}

func getWorkspaceQueueLayout(app *services.ItemApplicationService) readOperation[services.QueueLayoutView] {
	return func(r *http.Request) (services.QueueLayoutView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		return queueLayoutResult(app.GetQueueLayout(r.Context(), user.ID, workspaceID, nil))
	}
}

func getCollectionQueueLayout(app *services.ItemApplicationService) readOperation[services.QueueLayoutView] {
	return func(r *http.Request) (services.QueueLayoutView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		return queueLayoutResult(app.GetQueueLayout(r.Context(), user.ID, 0, &collectionID))
	}
}

func saveWorkspaceQueueLayout(app *services.ItemApplicationService) jsonOperation[queueLayoutRequest, services.QueueLayoutView] {
	return func(r *http.Request, input queueLayoutRequest) (services.QueueLayoutView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		return queueLayoutResult(app.SaveQueueLayout(r.Context(), auditActor(r, user), workspaceID, nil, queueLayoutInput(input)))
	}
}

func saveCollectionQueueLayout(app *services.ItemApplicationService) jsonOperation[queueLayoutRequest, services.QueueLayoutView] {
	return func(r *http.Request, input queueLayoutRequest) (services.QueueLayoutView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return services.QueueLayoutView{}, err
		}
		return queueLayoutResult(app.SaveQueueLayout(r.Context(), auditActor(r, user), 0, &collectionID, queueLayoutInput(input)))
	}
}

func queueLayoutResult(layout *services.QueueLayoutView, err error) (services.QueueLayoutView, error) {
	if err != nil {
		return services.QueueLayoutView{}, queueError(err)
	}
	return *layout, nil
}

func queueLayoutInput(input queueLayoutRequest) services.QueueLayoutInput {
	refs := func(values []queueLayoutRef) []services.QueueRef {
		result := make([]services.QueueRef, len(values))
		for i, value := range values {
			result[i] = services.QueueRef{ID: value.ID, Key: value.Key}
		}
		return result
	}
	result := services.QueueLayoutInput{Ungrouped: refs(input.Ungrouped)}
	for _, group := range input.Groups {
		result.Groups = append(result.Groups, services.QueueLayoutGroup{ID: group.ID, Queues: refs(group.Queues)})
	}
	return result
}

func createWorkspaceQueueGroup(app *services.ItemApplicationService) jsonOperation[queueGroupWriteRequest, services.QueueGroupView] {
	return func(r *http.Request, input queueGroupWriteRequest) (services.QueueGroupView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueGroupView{}, err
		}
		workspaceID, err := resolveWorkspaceKey(app, r)
		if err != nil {
			return services.QueueGroupView{}, err
		}
		return queueGroupResult(app.CreateQueueGroup(auditActor(r, user), workspaceID, nil, queueGroupInput(input)))
	}
}

func createCollectionQueueGroup(app *services.ItemApplicationService) jsonOperation[queueGroupWriteRequest, services.QueueGroupView] {
	return func(r *http.Request, input queueGroupWriteRequest) (services.QueueGroupView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueGroupView{}, err
		}
		collectionID, err := pathID(r, "collection_id")
		if err != nil {
			return services.QueueGroupView{}, err
		}
		return queueGroupResult(app.CreateQueueGroup(auditActor(r, user), 0, &collectionID, queueGroupInput(input)))
	}
}

func updateQueueGroup(app *services.ItemApplicationService) jsonOperation[queueGroupWriteRequest, services.QueueGroupView] {
	return func(r *http.Request, input queueGroupWriteRequest) (services.QueueGroupView, error) {
		user, err := principal(r)
		if err != nil {
			return services.QueueGroupView{}, err
		}
		groupID, err := pathID(r, "group_id")
		if err != nil {
			return services.QueueGroupView{}, err
		}
		return queueGroupResult(app.UpdateQueueGroup(auditActor(r, user), groupID, queueGroupInput(input)))
	}
}

func deleteQueueGroup(app *services.ItemApplicationService) commandOperation {
	return func(r *http.Request) error {
		user, err := principal(r)
		if err != nil {
			return err
		}
		groupID, err := pathID(r, "group_id")
		if err != nil {
			return err
		}
		return queueGroupError(app.DeleteQueueGroup(auditActor(r, user), groupID))
	}
}

func queueGroupResult(group *services.QueueGroupView, err error) (services.QueueGroupView, error) {
	if err != nil {
		return services.QueueGroupView{}, queueGroupError(err)
	}
	return *group, nil
}

func queueGroupInput(input queueGroupWriteRequest) services.QueueGroupInput {
	return services.QueueGroupInput{
		NameSet:        input.Name.Set,
		Name:           input.Name.Value,
		DescriptionSet: input.Description.Set,
		Description:    optionalNullableValue(input.Description),
		ColorSet:       input.Color.Set,
		Color:          optionalNullableValue(input.Color),
	}
}

func resolveWorkspaceKey(app *services.ItemApplicationService, r *http.Request) (int, error) {
	workspaceID, err := app.ResolveWorkspaceIDByKey(r.PathValue("workspace_key"))
	if errors.Is(err, repository.ErrNotFound) {
		return 0, newError(http.StatusNotFound, "not_found", "Workspace was not found")
	}
	if err != nil {
		return 0, internalError(err)
	}
	return workspaceID, nil
}

// queueGroupError maps queue-group failures like queueError, naming the
// group in the not-found message.
func queueGroupError(err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return newError(http.StatusNotFound, "not_found", "Queue group was not found")
	}
	return queueError(err)
}

func queueError(err error) error {
	if err == nil {
		return nil
	}
	var validation *services.QueueValidationError
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "Queue was not found")
	case errors.As(err, &validation):
		return newError(http.StatusBadRequest, "invalid_request", validation.Message)
	case errors.Is(err, services.ErrQLQuery):
		return newError(http.StatusBadRequest, "invalid_request", err.Error())
	default:
		return internalError(err)
	}
}
