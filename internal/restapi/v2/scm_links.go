package v2

import (
	"context"
	"errors"
	"net/http"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/scm"
	"windshift/internal/services"
	"windshift/internal/utils"
)

// scmItemLinkApplication is the read-only application surface for item SCM
// links. The concrete service reads stored rows only; it never constructs a
// provider or refreshes credentials.
type scmItemLinkApplication interface {
	ListForItem(ctx context.Context, userID int, reference services.ItemReference) ([]models.ItemSCMLink, error)
}

// scmItemWorkflowApplication is the provider-backed item development surface.
// Each operation resolves the item and requires item view or edit permission
// in its workspace before contacting a provider.
type scmItemWorkflowApplication interface {
	ListRepositories(ctx context.Context, userID int, reference services.ItemReference) ([]repository.SCMItemRepository, error)
	CreateBranch(ctx context.Context, userID int, reference services.ItemReference, request scm.ItemBranchRequest) (*scm.ItemBranchResult, error)
	CreatePullRequest(ctx context.Context, userID, linkID int, request scm.ItemPullRequestRequest) (*scm.ItemPullRequestResult, error)
}

// scmItemLinkDTO is the allowlisted response projection. Provider
// credentials cannot enter it, and stored URLs pass through the shared SCM
// URL policy before they are echoed.
type scmItemLinkDTO struct {
	ID                    int                    `json:"id"`
	ItemID                int                    `json:"item_id"`
	WorkspaceRepositoryID int                    `json:"workspace_repository_id"`
	LinkType              models.SCMLinkType     `json:"link_type"`
	ExternalID            string                 `json:"external_id"`
	ExternalURL           string                 `json:"external_url,omitempty"`
	Title                 string                 `json:"title,omitempty"`
	State                 models.SCMLinkState    `json:"state,omitempty"`
	AuthorExternalID      string                 `json:"author_external_id,omitempty"`
	AuthorName            string                 `json:"author_name,omitempty"`
	DetectionSource       string                 `json:"detection_source,omitempty"`
	RepositoryName        string                 `json:"repository_name,omitempty"`
	RepositoryURL         string                 `json:"repository_url,omitempty"`
	ProviderType          models.SCMProviderType `json:"provider_type,omitempty"`
	CreatedAt             time.Time              `json:"created_at"`
	UpdatedAt             time.Time              `json:"updated_at"`
}

// itemSCMRepositoryDTO is the repository picker projection. It carries no
// credential material and sanitizes the stored repository URL.
type itemSCMRepositoryDTO struct {
	ID             int                    `json:"id"`
	ProviderType   models.SCMProviderType `json:"provider_type"`
	ProviderName   string                 `json:"provider_name"`
	RepositoryName string                 `json:"repository_name"`
	RepositoryURL  string                 `json:"repository_url"`
	DefaultBranch  string                 `json:"default_branch"`
}

// createItemSCMBranchRequest creates a branch, and optionally a draft pull
// request, for an item.
type createItemSCMBranchRequest struct {
	WorkspaceRepositoryID int    `json:"workspace_repository_id"`
	BranchName            string `json:"branch_name"`
	BaseBranch            string `json:"base_branch,omitempty"`
	CreatePR              bool   `json:"create_pr,omitempty"`
	PRTitle               string `json:"pr_title,omitempty"`
	PRBody                string `json:"pr_body,omitempty"`
}

// itemSCMBranchDTO reports the provider results that exist. Warnings describe
// steps that failed after the branch was created.
type itemSCMBranchDTO struct {
	BranchURL string   `json:"branch_url"`
	LinkID    int      `json:"link_id"`
	PRURL     string   `json:"pr_url,omitempty"`
	PRNumber  int      `json:"pr_number,omitempty"`
	PRLinkID  int      `json:"pr_link_id,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

// createItemSCMPullRequestRequest opens a pull request from a stored branch
// link. Empty fields fall back to the repository default branch, item key, and
// title.
type createItemSCMPullRequestRequest struct {
	PRTitle    string `json:"pr_title,omitempty"`
	PRBody     string `json:"pr_body,omitempty"`
	BaseBranch string `json:"base_branch,omitempty"`
}

// itemSCMPullRequestDTO reports the created pull request and its stored link.
type itemSCMPullRequestDTO struct {
	PRURL    string          `json:"pr_url"`
	PRNumber int             `json:"pr_number"`
	PRLink   *scmItemLinkDTO `json:"pr_link,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
}

func registerSCMLinkRoutes(builder *routeBuilder, links scmItemLinkApplication, workflow scmItemWorkflowApplication) {
	builder.Read("/items/{item_id}/scm-links", AuthAuthenticated, []string{"items:read"}, listItemSCMLinks(links))
	builder.Read("/items/{item_id}/scm-repositories", AuthAuthenticated, []string{"items:read"}, listItemSCMRepositories(workflow))
	builder.JSON(http.MethodPost, "/items/{item_id}/scm-links/create-branch", http.StatusCreated, false, AuthAuthenticated, []string{"items:write"}, createItemSCMBranch(workflow))
	builder.JSON(http.MethodPost, "/item-scm-links/{link_id}/create-pr", http.StatusCreated, false, AuthAuthenticated, []string{"items:write"}, createItemSCMPullRequest(workflow))
}

func listItemSCMLinks(links scmItemLinkApplication) readOperation[[]scmItemLinkDTO] {
	return func(r *http.Request) ([]scmItemLinkDTO, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		reference, err := parseItemReference(r.PathValue("item_id"))
		if err != nil {
			return nil, err
		}
		result, err := links.ListForItem(r.Context(), user.ID, services.ItemReference{
			ID:           reference.ID,
			WorkspaceKey: reference.WorkspaceKey,
			ItemNumber:   reference.ItemNumber,
		})
		if err != nil {
			return nil, itemError(err)
		}
		return scmItemLinkDTOs(result), nil
	}
}

func listItemSCMRepositories(workflow scmItemWorkflowApplication) readOperation[[]itemSCMRepositoryDTO] {
	return func(r *http.Request) ([]itemSCMRepositoryDTO, error) {
		user, err := principal(r)
		if err != nil {
			return nil, err
		}
		reference, err := parseItemReference(r.PathValue("item_id"))
		if err != nil {
			return nil, err
		}
		result, err := workflow.ListRepositories(r.Context(), user.ID, services.ItemReference{
			ID:           reference.ID,
			WorkspaceKey: reference.WorkspaceKey,
			ItemNumber:   reference.ItemNumber,
		})
		if err != nil {
			return nil, itemSCMWorkflowError(err)
		}
		repositories := make([]itemSCMRepositoryDTO, 0, len(result))
		for _, repository := range result {
			repositories = append(repositories, itemSCMRepositoryDTO{
				ID:             repository.ID,
				ProviderType:   repository.ProviderType,
				ProviderName:   repository.ProviderName,
				RepositoryName: repository.RepositoryName,
				RepositoryURL:  scm.SanitizeLinkURL(repository.RepositoryURL),
				DefaultBranch:  repository.DefaultBranch,
			})
		}
		return repositories, nil
	}
}

func createItemSCMBranch(workflow scmItemWorkflowApplication) jsonOperation[createItemSCMBranchRequest, itemSCMBranchDTO] {
	return func(r *http.Request, request createItemSCMBranchRequest) (itemSCMBranchDTO, error) {
		user, err := principal(r)
		if err != nil {
			return itemSCMBranchDTO{}, err
		}
		reference, err := parseItemReference(r.PathValue("item_id"))
		if err != nil {
			return itemSCMBranchDTO{}, err
		}
		result, err := workflow.CreateBranch(r.Context(), user.ID, services.ItemReference{
			ID:           reference.ID,
			WorkspaceKey: reference.WorkspaceKey,
			ItemNumber:   reference.ItemNumber,
		}, scm.ItemBranchRequest{
			WorkspaceRepositoryID: request.WorkspaceRepositoryID,
			BranchName:            request.BranchName,
			BaseBranch:            request.BaseBranch,
			CreatePR:              request.CreatePR,
			PRTitle:               request.PRTitle,
			PRBody:                request.PRBody,
			ItemURL:               func(workspaceID, itemID int) string { return utils.PublicItemURL(r, workspaceID, itemID) },
		})
		if err != nil {
			return itemSCMBranchDTO{}, itemSCMWorkflowError(err)
		}
		return itemSCMBranchDTO{
			BranchURL: scm.SanitizeLinkURL(result.BranchURL),
			LinkID:    result.LinkID,
			PRURL:     scm.SanitizeLinkURL(result.PRURL),
			PRNumber:  result.PRNumber,
			PRLinkID:  result.PRLinkID,
			Warnings:  result.Warnings,
		}, nil
	}
}

func createItemSCMPullRequest(workflow scmItemWorkflowApplication) jsonOperation[createItemSCMPullRequestRequest, itemSCMPullRequestDTO] {
	return func(r *http.Request, request createItemSCMPullRequestRequest) (itemSCMPullRequestDTO, error) {
		user, err := principal(r)
		if err != nil {
			return itemSCMPullRequestDTO{}, err
		}
		linkID, err := pathID(r, "link_id")
		if err != nil {
			return itemSCMPullRequestDTO{}, err
		}
		result, err := workflow.CreatePullRequest(r.Context(), user.ID, linkID, scm.ItemPullRequestRequest{
			PRTitle:    request.PRTitle,
			PRBody:     request.PRBody,
			BaseBranch: request.BaseBranch,
			ItemURL:    func(workspaceID, itemID int) string { return utils.PublicItemURL(r, workspaceID, itemID) },
		})
		if err != nil {
			return itemSCMPullRequestDTO{}, itemSCMWorkflowError(err)
		}
		var link *scmItemLinkDTO
		if result.PRLink != nil {
			projected := scmItemLinkDTOFromModel(*result.PRLink)
			link = &projected
		}
		return itemSCMPullRequestDTO{
			PRURL:    scm.SanitizeLinkURL(result.PRURL),
			PRNumber: result.PRNumber,
			PRLink:   link,
			Warnings: result.Warnings,
		}, nil
	}
}

// itemSCMWorkflowError maps workflow failures onto the v2 error contract.
// Missing and hidden items share the same not-found response.
func itemSCMWorkflowError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repository.ErrNotFound):
		return newError(http.StatusNotFound, "not_found", "Item not found")
	case errors.Is(err, scm.ErrItemSCMRepositoryNotFound):
		return newError(http.StatusNotFound, "not_found", "Repository not found")
	case errors.Is(err, scm.ErrItemSCMLinkNotFound):
		return newError(http.StatusNotFound, "not_found", "Item SCM link not found")
	case errors.Is(err, scm.ErrItemSCMRepositoryRequired):
		apiErr := newError(http.StatusBadRequest, "invalid_request", "workspace_repository_id is required")
		apiErr.Details = map[string]any{"field": "workspace_repository_id"}
		return apiErr
	case errors.Is(err, scm.ErrItemSCMBranchNameRequired):
		apiErr := newError(http.StatusBadRequest, "invalid_request", "branch_name is required")
		apiErr.Details = map[string]any{"field": "branch_name"}
		return apiErr
	case errors.Is(err, scm.ErrItemSCMRepositoryWorkspace):
		apiErr := newError(http.StatusBadRequest, "invalid_request", "workspace_repository_id must belong to the item's workspace")
		apiErr.Details = map[string]any{"field": "workspace_repository_id"}
		return apiErr
	case errors.Is(err, scm.ErrItemSCMNotBranchLink):
		return newError(http.StatusBadRequest, "invalid_request", "Only branch links can create a pull request")
	case errors.Is(err, scm.ErrUserSCMNotConnected):
		return newError(http.StatusForbidden, "scm_not_connected", "Connect your SCM account before creating branches or pull requests")
	case errors.Is(err, scm.ErrItemSCMBranchExists):
		return newError(http.StatusConflict, "conflict", "A branch with this name already exists")
	case errors.Is(err, scm.ErrAlreadyExists):
		return newError(http.StatusConflict, "conflict", "A pull request already exists for this branch")
	default:
		return internalError(err)
	}
}

func scmItemLinkDTOs(links []models.ItemSCMLink) []scmItemLinkDTO {
	result := make([]scmItemLinkDTO, 0, len(links))
	for _, link := range links {
		result = append(result, scmItemLinkDTOFromModel(link))
	}
	return result
}

func scmItemLinkDTOFromModel(link models.ItemSCMLink) scmItemLinkDTO {
	return scmItemLinkDTO{
		ID:                    link.ID,
		ItemID:                link.ItemID,
		WorkspaceRepositoryID: link.WorkspaceRepositoryID,
		LinkType:              link.LinkType,
		ExternalID:            link.ExternalID,
		ExternalURL:           scm.SanitizeLinkURL(link.ExternalURL),
		Title:                 link.Title,
		State:                 link.State,
		AuthorExternalID:      link.AuthorExternalID,
		AuthorName:            link.AuthorName,
		DetectionSource:       link.DetectionSource,
		RepositoryName:        link.RepositoryName,
		RepositoryURL:         scm.SanitizeLinkURL(link.RepositoryURL),
		ProviderType:          link.ProviderType,
		CreatedAt:             link.CreatedAt,
		UpdatedAt:             link.UpdatedAt,
	}
}
