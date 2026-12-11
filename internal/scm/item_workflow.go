package scm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sanitize"
	"windshift/internal/services"
)

// itemSCMStore resolves items for the item SCM workflow.
type itemSCMStore interface {
	FindByIDWithDetailsContext(ctx context.Context, id int) (*models.Item, error)
	FindIDByKeyAndNumber(workspaceKey string, itemNumber int) (int, error)
}

// itemSCMPermissions checks the workspace authority the item SCM workflow
// requires. Hidden and forbidden resources both surface as missing.
type itemSCMPermissions interface {
	HasWorkspacePermission(userID, workspaceID int, permission string) (bool, error)
}

// Errors the item SCM workflow returns in addition to the provider errors it
// passes through unchanged.
var (
	// ErrItemSCMRepositoryRequired marks a branch request without a repository.
	ErrItemSCMRepositoryRequired = errors.New("workspace_repository_id is required")
	// ErrItemSCMBranchNameRequired marks a branch request without a name.
	ErrItemSCMBranchNameRequired = errors.New("branch_name is required")
	// ErrItemSCMRepositoryNotFound marks a repository the caller cannot use:
	// missing, inactive, on a disabled connection, or owned by another
	// workspace.
	ErrItemSCMRepositoryNotFound = errors.New("workspace repository not found")
	// ErrItemSCMLinkNotFound marks an item SCM link the caller cannot act on:
	// missing, on an item they cannot edit, or bound to a repository their item
	// no longer owns.
	ErrItemSCMLinkNotFound = errors.New("item SCM link not found")
	// ErrItemSCMNotBranchLink marks a pull-request request against a link that
	// does not record a branch.
	ErrItemSCMNotBranchLink = errors.New("can only create a pull request from a branch link")
	// ErrItemSCMBranchExists marks a branch name the provider already has.
	ErrItemSCMBranchExists = errors.New("branch already exists")
)

// itemSCMProviderTimeout bounds the provider round trips of one branch or
// pull-request creation. The link writes share the same budget.
const itemSCMProviderTimeout = 60 * time.Second

// ItemSCMWorkflow owns the provider-backed item development use cases:
// listing the repositories an item may open branches in, creating a branch
// (optionally with a draft pull request) for an item, and opening a pull
// request from a stored branch link. Authorization resolves the item and
// requires item view or edit permission in its workspace; missing and hidden
// items are indistinguishable.
type ItemSCMWorkflow struct {
	items itemSCMStore
	perms itemSCMPermissions
	links *repository.SCMWorkspaceRepository
	sync  *SyncService
}

// NewItemSCMWorkflow builds the workflow.
func NewItemSCMWorkflow(items itemSCMStore, perms itemSCMPermissions, links *repository.SCMWorkspaceRepository, sync *SyncService) *ItemSCMWorkflow {
	return &ItemSCMWorkflow{items: items, perms: perms, links: links, sync: sync}
}

// ItemURLBuilder returns the browser-visible link to an item for default
// pull-request bodies. Each surface supplies the request-derived link so the
// default body opens the item on the surface that created the pull request.
type ItemURLBuilder func(workspaceID, itemID int) string

// ItemBranchRequest describes a branch, and optional draft pull request, for
// an item. Empty PR fields fall back to the item key and title.
type ItemBranchRequest struct {
	WorkspaceRepositoryID int
	BranchName            string
	BaseBranch            string
	CreatePR              bool
	PRTitle               string
	PRBody                string
	ItemURL               ItemURLBuilder
}

// ItemBranchResult reports what the provider accepted. Warnings describe the
// parts that failed after the branch existed; LinkID and PRLinkID stay zero
// when the corresponding link could not be recorded.
type ItemBranchResult struct {
	BranchURL string
	LinkID    int
	PRURL     string
	PRNumber  int
	PRLinkID  int
	Warnings  []string
}

// ItemPullRequestRequest opens a pull request from a stored branch link. Empty
// fields fall back to the repository default branch, item key, and title.
type ItemPullRequestRequest struct {
	PRTitle    string
	PRBody     string
	BaseBranch string
	ItemURL    ItemURLBuilder
}

// ItemPullRequestResult reports the provider's pull request and the link that
// records it. PRLink stays nil when the link could not be recorded.
type ItemPullRequestResult struct {
	PRURL    string
	PRNumber int
	PRLink   *models.ItemSCMLink
	Warnings []string
}

// GetLink returns one stored link with its repository metadata. Callers that
// already checked item authority use it to echo the link they created or
// refreshed.
func (w *ItemSCMWorkflow) GetLink(ctx context.Context, linkID int) (*models.ItemSCMLink, error) {
	link, err := w.links.GetItemSCMLink(ctx, linkID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrItemSCMLinkNotFound
		}
		return nil, err
	}
	return link, nil
}

// ListRepositories returns the item's workspace repositories. The caller must
// be able to view the item.
func (w *ItemSCMWorkflow) ListRepositories(ctx context.Context, userID int, reference services.ItemReference) ([]repository.SCMItemRepository, error) {
	item, err := w.authorize(ctx, userID, reference, models.PermissionItemView)
	if err != nil {
		return nil, err
	}
	return w.links.ListItemRepositories(ctx, item.WorkspaceID)
}

// CreateBranch creates a branch in one of the item's workspace repositories
// and records it on the item, optionally followed by a draft pull request.
// Callers must be able to edit the item. A repository they cannot use, including
// one owned by another workspace, is reported as missing so repository ids are
// not probes. A failed pull request keeps the branch result and reports it in
// Warnings. The item change stream is published so linked clients refresh their
// SCM section.
func (w *ItemSCMWorkflow) CreateBranch(ctx context.Context, userID int, reference services.ItemReference, request ItemBranchRequest) (*ItemBranchResult, error) {
	warnings := sanitize.ApplyAllWithWarnings(
		sanitize.Pair{Target: &request.BranchName, Policy: sanitize.ShortIdentifier, Label: "Branch name"},
		sanitize.Pair{Target: &request.BaseBranch, Policy: sanitize.ShortIdentifier, Label: "Base branch"},
		sanitize.Pair{Target: &request.PRTitle, Policy: sanitize.PlainTextField, Label: "PR title"},
		sanitize.Pair{Target: &request.PRBody, Policy: sanitize.RichText, Label: "PR body"},
	)
	if request.WorkspaceRepositoryID == 0 {
		return nil, ErrItemSCMRepositoryRequired
	}
	if request.BranchName == "" {
		return nil, ErrItemSCMBranchNameRequired
	}

	item, err := w.authorize(ctx, userID, reference, models.PermissionItemEdit)
	if err != nil {
		return nil, err
	}
	repoWorkspaceID, err := w.links.GetActiveRepositoryWorkspaceID(request.WorkspaceRepositoryID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrItemSCMRepositoryNotFound
		}
		return nil, err
	}
	if repoWorkspaceID != item.WorkspaceID {
		return nil, ErrItemSCMRepositoryNotFound
	}

	providerCtx, cancel := context.WithTimeout(ctx, itemSCMProviderTimeout)
	defer cancel()

	branchURL, err := w.sync.CreateBranchForRepository(providerCtx, request.WorkspaceRepositoryID, request.BranchName, request.BaseBranch, userID)
	if err != nil {
		if errors.Is(err, ErrAlreadyExists) {
			return nil, ErrItemSCMBranchExists
		}
		return nil, err
	}

	result := &ItemBranchResult{BranchURL: branchURL, Warnings: warnings}
	linkID, err := w.sync.CreateItemSCMLink(providerCtx, item.ID, request.WorkspaceRepositoryID, "branch", request.BranchName, branchURL, request.BranchName)
	if err != nil {
		slog.Error("failed to record item branch link", slog.String("component", "scm_item_workflow"), slog.Int("item_id", item.ID), slog.Any("error", err))
		result.Warnings = append(result.Warnings, "The branch was created but its link could not be recorded.")
	} else {
		result.LinkID = linkID
	}

	if request.CreatePR {
		title := request.PRTitle
		if title == "" {
			title = w.defaultPRTitle(item)
		}
		body := request.PRBody
		if body == "" {
			body = defaultPRBody(item, request.ItemURL)
		}
		pullRequest, prURL, err := w.sync.CreatePullRequestForRepository(providerCtx, request.WorkspaceRepositoryID, CreatePROptions{
			Title:      title,
			Body:       body,
			HeadBranch: request.BranchName,
			BaseBranch: request.BaseBranch,
			Draft:      true,
		}, userID)
		if err != nil {
			slog.Error("failed to create pull request for item branch", slog.String("component", "scm_item_workflow"), slog.Int("item_id", item.ID), slog.Any("error", err))
			message := "The branch was created but the pull request could not be created."
			if errors.Is(err, ErrAlreadyExists) {
				message = "The branch was created but a pull request already exists for it."
			}
			result.Warnings = append(result.Warnings, message)
		} else {
			result.PRURL = prURL
			result.PRNumber = pullRequest.Number
			prLinkID, err := w.sync.CreateItemSCMLink(providerCtx, item.ID, request.WorkspaceRepositoryID, "pull_request", strconv.Itoa(pullRequest.Number), prURL, title)
			if err != nil {
				slog.Error("failed to record item pull request link", slog.String("component", "scm_item_workflow"), slog.Int("item_id", item.ID), slog.Any("error", err))
				result.Warnings = append(result.Warnings, "The pull request was created but its link could not be recorded.")
			} else {
				result.PRLinkID = prLinkID
			}
		}
	}

	services.PublishItemChange(item.ID)
	return result, nil
}

// CreatePullRequest opens a pull request for a stored branch link and records
// the pull request beside it. Callers must be able to edit the link's item.
// Every link they cannot act on, whether hidden, stale after a workspace move,
// or bound to a repository that is gone or disabled, is reported as missing so
// the response does not confirm that the link exists.
func (w *ItemSCMWorkflow) CreatePullRequest(ctx context.Context, userID, linkID int, request ItemPullRequestRequest) (*ItemPullRequestResult, error) {
	sanitize.ApplyAll(
		sanitize.Pair{Target: &request.PRTitle, Policy: sanitize.PlainTextField},
		sanitize.Pair{Target: &request.PRBody, Policy: sanitize.RichText},
		sanitize.Pair{Target: &request.BaseBranch, Policy: sanitize.ShortIdentifier},
	)

	link, err := w.links.GetItemSCMLink(ctx, linkID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrItemSCMLinkNotFound
		}
		return nil, err
	}

	item, err := w.authorize(ctx, userID, services.ItemReference{ID: link.ItemID}, models.PermissionItemEdit)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrItemSCMLinkNotFound
		}
		return nil, err
	}
	repoWorkspaceID, err := w.links.GetActiveRepositoryWorkspaceID(link.WorkspaceRepositoryID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrItemSCMLinkNotFound
		}
		return nil, err
	}
	if repoWorkspaceID != item.WorkspaceID {
		return nil, ErrItemSCMLinkNotFound
	}
	if link.LinkType != models.SCMLinkTypeBranch {
		return nil, ErrItemSCMNotBranchLink
	}

	baseBranch := request.BaseBranch
	if baseBranch == "" {
		baseBranch = w.repositoryDefaultBranch(link.WorkspaceRepositoryID)
	}
	title := request.PRTitle
	if title == "" {
		title = w.defaultPRTitle(item)
	}
	body := request.PRBody
	if body == "" {
		body = defaultPRBody(item, request.ItemURL)
	}

	providerCtx, cancel := context.WithTimeout(ctx, itemSCMProviderTimeout)
	defer cancel()

	pullRequest, prURL, err := w.sync.CreatePullRequestForRepository(providerCtx, link.WorkspaceRepositoryID, CreatePROptions{
		Title:      title,
		Body:       body,
		HeadBranch: link.ExternalID,
		BaseBranch: baseBranch,
	}, userID)
	if err != nil {
		return nil, err
	}

	result := &ItemPullRequestResult{PRURL: prURL, PRNumber: pullRequest.Number}
	prLinkID, err := w.sync.CreateItemSCMLink(providerCtx, item.ID, link.WorkspaceRepositoryID, "pull_request", strconv.Itoa(pullRequest.Number), prURL, title)
	if err != nil {
		slog.Error("failed to record item pull request link", slog.String("component", "scm_item_workflow"), slog.Int("item_id", item.ID), slog.Any("error", err))
		result.Warnings = append(result.Warnings, "The pull request was created but its link could not be recorded.")
	} else if created, err := w.findLink(ctx, item.ID, item.WorkspaceID, prLinkID); err == nil {
		result.PRLink = created
	}

	services.PublishItemChange(item.ID)
	return result, nil
}

// authorize resolves the item reference and requires the given workspace
// permission. Missing and forbidden items both return repository.ErrNotFound.
func (w *ItemSCMWorkflow) authorize(ctx context.Context, userID int, reference services.ItemReference, permission string) (*models.Item, error) {
	itemID := reference.ID
	if itemID == 0 {
		resolvedID, err := w.items.FindIDByKeyAndNumber(reference.WorkspaceKey, reference.ItemNumber)
		if err != nil {
			return nil, err
		}
		itemID = resolvedID
	}
	item, err := w.items.FindByIDWithDetailsContext(ctx, itemID)
	if err != nil {
		return nil, err
	}
	allowed, err := w.perms.HasWorkspacePermission(userID, item.WorkspaceID, permission)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, repository.ErrNotFound
	}
	return item, nil
}

// findLink returns the stored link with its repository metadata.
func (w *ItemSCMWorkflow) findLink(ctx context.Context, itemID, workspaceID, linkID int) (*models.ItemSCMLink, error) {
	links, err := w.links.ListItemSCMLinks(ctx, itemID, workspaceID)
	if err != nil {
		return nil, err
	}
	for index := range links {
		if links[index].ID == linkID {
			return &links[index], nil
		}
	}
	return nil, ErrItemSCMLinkNotFound
}

// repositoryDefaultBranch falls back to "main" when the repository cannot be
// read, matching the provider's own default.
func (w *ItemSCMWorkflow) repositoryDefaultBranch(repositoryID int) string {
	repo, err := w.links.GetRepositoryByID(repositoryID)
	if err != nil || repo.DefaultBranch == "" {
		return "main"
	}
	return repo.DefaultBranch
}

func (w *ItemSCMWorkflow) defaultPRTitle(item *models.Item) string {
	return itemSCMItemKey(item) + ": " + item.Title
}

func defaultPRBody(item *models.Item, itemURL ItemURLBuilder) string {
	key := itemSCMItemKey(item)
	if itemURL == nil {
		return "Linked to " + key
	}
	url := itemURL(item.WorkspaceID, item.ID)
	if url == "" {
		return "Linked to " + key
	}
	return fmt.Sprintf("Linked to [%s](%s)", key, url)
}

func itemSCMItemKey(item *models.Item) string {
	return fmt.Sprintf("%s-%d", item.WorkspaceKey, item.WorkspaceItemNumber)
}
