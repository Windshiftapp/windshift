package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"windshift/internal/models"
	"windshift/internal/queryauth"
	"windshift/internal/repository"
	"windshift/internal/validation"
)

// ItemSelectionPath is the authorization/query strategy chosen before any
// workspace enumeration.
type ItemSelectionPath string

const (
	// ItemSelectionPathA is the targeted single-workspace plain read path.
	ItemSelectionPathA ItemSelectionPath = "A"
	// ItemSelectionPathB is the effective-scope path used for unbounded reads
	// and any actual QL/Saved/Queue filter.
	ItemSelectionPathB ItemSelectionPath = "B"
	// ItemSelectionPathStop means the caller has an explicit empty grant.
	ItemSelectionPathStop ItemSelectionPath = "stop"
)

// ItemSelectionInput carries the trusted reader context separately from
// requested output filters. QL fields are raw user/saved input, never
// precompiled SQL.
type ItemSelectionInput struct {
	Reader           ReaderScope
	WorkspaceID      int
	WorkspaceIDs     []int
	CollectionID     int
	QL               string
	SubQL            string
	InferredSearchQL bool
	QueueFilter      bool
	SavedFilter      bool
	UnknownFootprint bool
	Filters          ItemFilters
	ExcludePersonal  bool
}

// ItemSelectionPlan records the classification decision and the trusted
// context/adapters need to resolve scope without enumerating workspaces.
type ItemSelectionPlan struct {
	Path                  ItemSelectionPath
	Reader                ReaderScope
	OutputWorkspaceID     int
	OutputWorkspaceIDs    []int
	ExcludePersonal       bool
	CollectionID          int
	CollectionWorkspaceID int
	CollectionHasQL       bool
	KnownWorkspaceID      int
	EmptyGrant            bool
}

func (p ItemSelectionPlan) String() string {
	return string(p.Path)
}

// ItemSelectionRequestFromList builds the classification input for an item
// list/search request.
func ItemSelectionRequestFromList(request ItemListRequest, reader ReaderScope) ItemSelectionInput {
	if reader.UserID == 0 {
		reader.UserID = request.UserID
	}
	return ItemSelectionInput{
		Reader:          reader,
		WorkspaceID:     request.WorkspaceID,
		WorkspaceIDs:    request.WorkspaceIDs,
		CollectionID:    request.CollectionID,
		QL:              request.QL,
		SubQL:           request.SubQL,
		Filters:         request.Filters,
		ExcludePersonal: request.ExcludePersonal,
	}
}

// ClassifyItemSelection chooses A/B/stop without resolving workspace access
// or enumerating workspaces. Collection visibility is checked before its saved
// query is used, while collection ownership stays distinct from item scope.
func (s *ItemApplicationService) ClassifyItemSelection(ctx context.Context, input ItemSelectionInput) (ItemSelectionPlan, error) {
	if input.Reader.UserID == 0 {
		return ItemSelectionPlan{}, &validation.ValidationError{Field: "user_id", Message: "reader user is required"}
	}
	if input.WorkspaceID < 0 || input.CollectionID < 0 {
		return ItemSelectionPlan{}, &validation.ValidationError{Field: "workspace_id", Message: "workspace and collection ids must be non-negative"}
	}
	for _, id := range input.WorkspaceIDs {
		if id <= 0 {
			return ItemSelectionPlan{}, &validation.ValidationError{Field: "workspace_id", Message: "workspace ids must be positive"}
		}
	}
	plan := ItemSelectionPlan{
		Reader:             input.Reader,
		OutputWorkspaceID:  input.WorkspaceID,
		OutputWorkspaceIDs: slices.Clone(input.WorkspaceIDs),
		ExcludePersonal:    input.ExcludePersonal,
		CollectionID:       input.CollectionID,
	}
	if input.Reader.WorkspaceIDs != nil && len(input.Reader.WorkspaceIDs) == 0 {
		plan.Path = ItemSelectionPathStop
		plan.EmptyGrant = true
		return plan, nil
	}

	var collection *repository.CollectionRecord
	if input.CollectionID > 0 {
		var err error
		collection, err = repository.NewCollectionRepository(s.db).GetByID(input.CollectionID)
		if errors.Is(err, repository.ErrNotFound) {
			return ItemSelectionPlan{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, input.CollectionID)
		}
		if err != nil {
			return ItemSelectionPlan{}, err
		}
		if collection.IsPrivate && (collection.CreatedBy == nil || *collection.CreatedBy != input.Reader.UserID) {
			return ItemSelectionPlan{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, input.CollectionID)
		}
		if collection.WorkspaceID != nil {
			plan.CollectionWorkspaceID = *collection.WorkspaceID
			if input.Reader.WorkspaceIDs != nil && !slices.Contains(input.Reader.WorkspaceIDs, plan.CollectionWorkspaceID) {
				return ItemSelectionPlan{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, input.CollectionID)
			}
			if input.WorkspaceID > 0 && input.WorkspaceID != plan.CollectionWorkspaceID {
				return ItemSelectionPlan{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, input.CollectionID)
			}
			if len(input.WorkspaceIDs) > 0 && !slices.Contains(input.WorkspaceIDs, plan.CollectionWorkspaceID) {
				return ItemSelectionPlan{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, input.CollectionID)
			}
		}
		plan.CollectionHasQL = strings.TrimSpace(collection.QLQuery) != ""
	}

	hasActualQL := strings.TrimSpace(input.QL) != "" ||
		strings.TrimSpace(input.SubQL) != "" ||
		strings.TrimSpace(input.Filters.QLQuery) != "" ||
		input.InferredSearchQL || input.QueueFilter || input.SavedFilter ||
		plan.CollectionHasQL || input.UnknownFootprint
	knownWorkspaceID := input.WorkspaceID
	if knownWorkspaceID == 0 && len(input.WorkspaceIDs) == 1 {
		knownWorkspaceID = input.WorkspaceIDs[0]
	}
	if knownWorkspaceID == 0 && plan.CollectionWorkspaceID > 0 {
		knownWorkspaceID = plan.CollectionWorkspaceID
	}
	if knownWorkspaceID == 0 && input.Reader.WorkspaceIDs != nil && len(input.Reader.WorkspaceIDs) == 1 {
		knownWorkspaceID = input.Reader.WorkspaceIDs[0]
	}
	plan.KnownWorkspaceID = knownWorkspaceID

	if hasActualQL || knownWorkspaceID <= 0 {
		plan.Path = ItemSelectionPathB
		return plan, nil
	}
	plan.Path = ItemSelectionPathA
	return plan, nil
}

// ResolvedItemSelection is the request-lifetime authorization result used by
// both selection paths. Path A carries a single validated workspace equality;
// Path B carries one effective relation policy shared by outer and nested SQL.
type ResolvedItemSelection struct {
	Plan         ItemSelectionPlan
	Policy       *queryauth.WorkspacePolicy
	WorkspaceID  int
	WorkspaceIDs []int
	Empty        bool
}

// ResolveItemSelection classifies and resolves access once. A targeted plan
// performs only a single-workspace check (zero full-set resolutions); B
// resolves the actor/grant intersection at most once and fails closed on a
// permission lookup error or an unauthorized collection workspace.
func (s *ItemApplicationService) ResolveItemSelection(ctx context.Context, input ItemSelectionInput) (ResolvedItemSelection, error) {
	if provenance, script := ActionScriptProvenanceFrom(ctx); script {
		if provenance.WorkspaceID <= 0 {
			return ResolvedItemSelection{}, repository.ErrNotFound
		}
		if input.Reader.WorkspaceIDs != nil && !slices.Contains(input.Reader.WorkspaceIDs, provenance.WorkspaceID) {
			return ResolvedItemSelection{}, repository.ErrNotFound
		}
		input.Reader.WorkspaceIDs = []int{provenance.WorkspaceID}
	}
	plan, err := s.ClassifyItemSelection(ctx, input)
	if err != nil {
		return ResolvedItemSelection{}, err
	}
	resolved := ResolvedItemSelection{Plan: plan, WorkspaceID: plan.OutputWorkspaceID, WorkspaceIDs: slices.Clone(plan.OutputWorkspaceIDs)}
	switch plan.Path {
	case ItemSelectionPathStop:
		resolved.Empty = true
		resolved.WorkspaceIDs = []int{}
		return resolved, nil
	case ItemSelectionPathA:
		granted := plan.Reader.WorkspaceIDs == nil || slices.Contains(plan.Reader.WorkspaceIDs, plan.KnownWorkspaceID)
		if len(plan.OutputWorkspaceIDs) > 0 && !slices.Contains(plan.OutputWorkspaceIDs, plan.KnownWorkspaceID) {
			granted = false
		}
		allowed := false
		var err error
		if granted {
			allowed, err = s.perm.TargetedWorkspaceAllowed(plan.Reader.UserID, plan.KnownWorkspaceID, models.PermissionItemView, plan.ExcludePersonal)
			if err != nil {
				return ResolvedItemSelection{}, err
			}
		}
		if !allowed {
			if plan.CollectionID > 0 && plan.CollectionWorkspaceID > 0 {
				return ResolvedItemSelection{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, plan.CollectionID)
			}
			resolved.Empty = true
			resolved.WorkspaceID = 0
			resolved.WorkspaceIDs = []int{}
			return resolved, nil
		}
		resolved.WorkspaceID = plan.KnownWorkspaceID
		resolved.WorkspaceIDs = []int{plan.KnownWorkspaceID}
		return resolved, nil
	case ItemSelectionPathB:
		policy, err := s.perm.ResolveEffectiveWorkspacePolicy(plan.Reader, models.PermissionItemView, plan.ExcludePersonal)
		if err != nil {
			return ResolvedItemSelection{}, err
		}
		if plan.CollectionID > 0 && plan.CollectionWorkspaceID > 0 && !policy.IsSystemAdmin() && !slices.Contains(policy.WorkspaceIDs(), plan.CollectionWorkspaceID) {
			return ResolvedItemSelection{}, fmt.Errorf("%w: %d", ErrCollectionNotFound, plan.CollectionID)
		}
		resolved.Policy = policy
		if policy.Empty() {
			resolved.Empty = true
		}
		return resolved, nil
	default:
		return ResolvedItemSelection{}, fmt.Errorf("unknown item selection path %q", plan.Path)
	}
}

// ListWithQLParamsForSelection maps a resolved selection onto the CRUD list
// contract without re-resolving workspace access in CRUD.
func ListWithQLParamsForSelection(request ItemListRequest, resolved ResolvedItemSelection) ListWithQLParams {
	params := ListWithQLParams{
		WorkspaceID:      request.WorkspaceID,
		CollectionID:     request.CollectionID,
		QLQuery:          request.QL,
		SubQLQuery:       request.SubQL,
		WorkspaceIDs:     resolved.WorkspaceIDs,
		UserID:           resolved.Plan.Reader.UserID,
		Filters:          request.Filters,
		Pagination:       request.Pagination,
		SortBy:           request.SortBy,
		SortAsc:          request.SortAsc,
		OmitDescriptions: request.OmitDescriptions,
		Policy:           resolved.Policy,
		PolicyProvided:   true,
	}
	if resolved.Plan.Path == ItemSelectionPathA {
		params.WorkspaceID = resolved.WorkspaceID
		params.WorkspaceIDs = []int{resolved.WorkspaceID}
		params.ParentWorkspaceIDs = []int{resolved.WorkspaceID}
		params.TargetValidated = true
		params.Policy = nil
	}
	return params
}
