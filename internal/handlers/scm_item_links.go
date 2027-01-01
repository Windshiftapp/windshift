package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sanitize"
	"windshift/internal/scm"
	"windshift/internal/scmhooks"
	"windshift/internal/services"
	"windshift/internal/sso"
	"windshift/internal/utils"
)

// SCMItemLinksHandler handles item SCM link endpoints
type SCMItemLinksHandler struct {
	db                database.Database
	encryption        *sso.SecretEncryption
	syncService       *scm.SyncService
	webhookRepo       *repository.SCMWebhookRepository
	credResolver      *scm.CredentialResolver
	permissionService *services.PermissionService
	baseURL           string
	workflow          *scm.ItemSCMWorkflow
	issueReconciler   *scmhooks.IssueReconciler
	issueSyncService  *scm.IssueSyncService
}

// Errors returned when a managed webhook cannot be provisioned.
var (
	// ErrManagedWebhookUnsupported marks providers whose hooks stay manual.
	ErrManagedWebhookUnsupported = errors.New("connection cannot manage repository webhooks")
	// ErrWebhookCallbackUnavailable marks a deployment without a public URL.
	ErrWebhookCallbackUnavailable = errors.New("no public callback URL is configured (BASE_URL)")
)

// ItemSCMLinkResponse represents an SCM link for API responses
type ItemSCMLinkResponse struct {
	ID                    int       `json:"id"`
	ItemID                int       `json:"item_id"`
	WorkspaceRepositoryID int       `json:"workspace_repository_id"`
	LinkType              string    `json:"link_type"`
	ExternalID            string    `json:"external_id"`
	ExternalURL           string    `json:"external_url,omitempty"`
	Title                 string    `json:"title,omitempty"`
	State                 string    `json:"state,omitempty"`
	AuthorExternalID      string    `json:"author_external_id,omitempty"`
	AuthorName            string    `json:"author_name,omitempty"`
	DetectionSource       string    `json:"detection_source,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
	// Joined fields
	RepositoryName string `json:"repository_name,omitempty"`
	RepositoryURL  string `json:"repository_url,omitempty"`
	ProviderType   string `json:"provider_type,omitempty"`
	AuthMethod     string `json:"auth_method,omitempty"`
}

// CreateItemSCMLinkRequest represents a request to create an SCM link
type CreateItemSCMLinkRequest struct {
	WorkspaceRepositoryID int    `json:"workspace_repository_id"`
	LinkType              string `json:"link_type"`
	ExternalID            string `json:"external_id"`
	ExternalURL           string `json:"external_url,omitempty"`
	Title                 string `json:"title,omitempty"`
	State                 string `json:"state,omitempty"`
	AuthorName            string `json:"author_name,omitempty"`
}

// CreateBranchForItemRequest represents a request to create a branch (and optionally PR) for an item
type CreateBranchForItemRequest struct {
	WorkspaceRepositoryID int    `json:"workspace_repository_id"`
	BranchName            string `json:"branch_name"`
	BaseBranch            string `json:"base_branch,omitempty"`
	CreatePR              bool   `json:"create_pr"`
	PRTitle               string `json:"pr_title,omitempty"`
	PRBody                string `json:"pr_body,omitempty"`
}

// CreateBranchForItemResponse represents the response from creating a branch
type CreateBranchForItemResponse struct {
	BranchURL string `json:"branch_url"`
	PRURL     string `json:"pr_url,omitempty"`
	PRNumber  int    `json:"pr_number,omitempty"`
	LinkID    int    `json:"link_id"`
	PRLinkID  int    `json:"pr_link_id,omitempty"`
}

// NewSCMItemLinksHandler creates a new item SCM links handler. workflow owns
// the provider-backed branch and pull-request use cases for every API surface.
func NewSCMItemLinksHandler(db database.Database, encryption *sso.SecretEncryption, permissionService *services.PermissionService, baseURL string, workflow *scm.ItemSCMWorkflow, pools ...*scm.HTTPClientPool) *SCMItemLinksHandler {
	syncService := scm.NewSyncService(db, encryption, pools...)
	if workflow == nil {
		workflow = scm.NewItemSCMWorkflow(
			repository.NewItemRepository(db),
			permissionService,
			repository.NewSCMWorkspaceRepository(db),
			syncService,
		)
	}
	return &SCMItemLinksHandler{
		db:                db,
		encryption:        encryption,
		syncService:       syncService,
		webhookRepo:       repository.NewSCMWebhookRepository(db),
		credResolver:      scm.NewCredentialResolver(db, encryption, pools...),
		permissionService: permissionService,
		baseURL:           strings.TrimRight(baseURL, "/"),
		workflow:          workflow,
	}
}

// SetIssueSync connects issue sync so inbound issue webhooks reconcile just
// the affected issue. Call before serving traffic; a nil service disables the
// issue-event path and leaves deliveries as accepted no-ops.
func (h *SCMItemLinksHandler) SetIssueSync(service *scm.IssueSyncService) {
	if service == nil {
		return
	}
	h.issueSyncService = service
	h.issueReconciler = scmhooks.NewIssueReconciler(scmhooks.IssueReconcilerOptions{
		SyncIssue: service.SyncIssueByNumber,
		Complete:  h.webhookRepo.CompleteDelivery,
	})
}

// StopIssueReconciler cancels pending issue bursts and waits for in-flight
// reconciliations during shutdown.
func (h *SCMItemLinksHandler) StopIssueReconciler() {
	if h.issueReconciler != nil {
		h.issueReconciler.Stop()
	}
}

// GetItemSCMLinks returns all SCM links for an item
func (h *SCMItemLinksHandler) GetItemSCMLinks(w http.ResponseWriter, r *http.Request) {
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	if !CheckItemPermission(w, r, repository.NewItemRepository(h.db), h.permissionService, itemID, models.PermissionItemView) {
		return
	}
	itemWorkspaceID, err := repository.NewItemRepository(h.db).GetWorkspaceID(itemID)
	if err != nil {
		respondNotFound(w, r, "item")
		return
	}

	rows, err := h.db.Query(`
		SELECT
			isl.id, isl.item_id, isl.workspace_repository_id, isl.link_type,
			isl.external_id, isl.external_url, isl.title, isl.state,
			isl.author_external_id, isl.author_name, isl.detection_source,
			isl.created_at, isl.updated_at,
			wr.repository_name, wr.repository_url,
			sp.provider_type, sp.auth_method
		FROM item_scm_links isl
		JOIN workspace_repositories wr ON wr.id = isl.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE isl.item_id = ? AND wsc.workspace_id = ? AND `+repository.SCMNonPersonalWorkspaceSQL+`
		ORDER BY isl.created_at DESC
	`, itemID, itemWorkspaceID)
	if err != nil {
		slog.Error("failed to get links", slog.String("component", "scm_item_links"), slog.Any("error", err))
		respondInternalError(w, r, err)
		return
	}
	defer func() { _ = rows.Close() }()

	links := []ItemSCMLinkResponse{}
	hasOAuthPRLinks := false
	for rows.Next() {
		var link ItemSCMLinkResponse
		var externalURL, title, state, authorExternalID, authorName, detectionSource sql.NullString

		err := rows.Scan(
			&link.ID, &link.ItemID, &link.WorkspaceRepositoryID, &link.LinkType,
			&link.ExternalID, &externalURL, &title, &state,
			&authorExternalID, &authorName, &detectionSource,
			&link.CreatedAt, &link.UpdatedAt,
			&link.RepositoryName, &link.RepositoryURL,
			&link.ProviderType, &link.AuthMethod,
		)
		if err != nil {
			slog.Error("failed to scan link", slog.String("component", "scm_item_links"), slog.Any("error", err))
			continue
		}

		if externalURL.Valid {
			link.ExternalURL = externalURL.String
		}
		if title.Valid {
			link.Title = title.String
		}
		if state.Valid {
			link.State = state.String
		}
		if authorExternalID.Valid {
			link.AuthorExternalID = authorExternalID.String
		}
		if authorName.Valid {
			link.AuthorName = authorName.String
		}
		if detectionSource.Valid {
			link.DetectionSource = detectionSource.String
		}

		// Refresh non-merged OAuth PR links after the response completes.
		if link.AuthMethod == string(models.SCMAuthMethodOAuth) && link.LinkType == "pull_request" && link.State != "merged" {
			hasOAuthPRLinks = true
		}

		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		respondInternalError(w, r, err)
		return
	}

	respondJSONOK(w, links)

	// Preserve request values but detach cancellation so the OAuth refresh can finish after the response.
	if hasOAuthPRLinks {
		if user := utils.GetCurrentUser(r); user != nil {
			detached := context.WithoutCancel(r.Context())
			go func() {
				bgCtx, cancel := context.WithTimeout(detached, 30*time.Second)
				defer cancel()
				if err := h.syncService.RefreshOAuthLinksForItem(bgCtx, itemID, user.ID); err != nil {
					slog.Warn("Background OAuth link refresh failed", slog.String("component", "scm_item_links"), slog.Int("item_id", itemID), slog.Any("error", err))
				}
			}()
		}
	}
}

// CreateItemSCMLink creates a new SCM link for an item
func (h *SCMItemLinksHandler) CreateItemSCMLink(w http.ResponseWriter, r *http.Request) {
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	var err error

	if !CheckItemPermission(w, r, repository.NewItemRepository(h.db), h.permissionService, itemID, models.PermissionItemEdit) {
		return
	}

	req, ok := decodeJSON[CreateItemSCMLinkRequest](w, r)
	if !ok {
		return
	}
	// Sanitize fields rendered in the item and SCM views; SCM identifiers stay raw.
	warnings := sanitize.ApplyAllWithWarnings(
		sanitize.Pair{Target: &req.Title, Policy: sanitize.PlainTextField, Label: "Title"},
		sanitize.Pair{Target: &req.AuthorName, Policy: sanitize.PlainTextField, Label: "Author name"},
		sanitize.Pair{Target: &req.State, Policy: sanitize.ShortIdentifier, Label: "State"},
	)

	if req.WorkspaceRepositoryID == 0 {
		respondValidationError(w, r, "workspace_repository_id is required")
		return
	}
	if req.LinkType == "" {
		respondValidationError(w, r, "link_type is required")
		return
	}
	if req.ExternalID == "" {
		respondValidationError(w, r, "external_id is required")
		return
	}

	linkType := models.SCMLinkType(req.LinkType)
	if linkType != models.SCMLinkTypePullRequest &&
		linkType != models.SCMLinkTypeCommit &&
		linkType != models.SCMLinkTypeBranch {
		respondValidationError(w, r, "Invalid link_type. Must be pull_request, commit, or branch")
		return
	}

	exists, err := repository.NewItemRepository(h.db).Exists(itemID)
	if err != nil {
		respondInternalError(w, r, fmt.Errorf("failed to verify item: %w", err))
		return
	}
	if !exists {
		respondNotFound(w, r, "item")
		return
	}

	var repoWorkspaceID, itemWorkspaceID int
	err = h.db.QueryRow(`
		SELECT wsc.workspace_id
		FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE wr.id = ? AND wr.is_active = true AND `+repository.SCMConnectionUsableSQL+`
	`, req.WorkspaceRepositoryID).Scan(&repoWorkspaceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondNotFound(w, r, "repository")
		} else {
			respondInternalError(w, r, fmt.Errorf("failed to verify repository: %w", err))
		}
		return
	}

	itemWorkspaceID, err = repository.NewItemRepository(h.db).GetWorkspaceID(itemID)
	if err != nil {
		respondInternalError(w, r, fmt.Errorf("failed to verify item workspace: %w", err))
		return
	}

	if repoWorkspaceID != itemWorkspaceID {
		respondValidationError(w, r, "Repository does not belong to the item's workspace")
		return
	}

	var id int64
	err = h.db.QueryRowWrite(`
		INSERT INTO item_scm_links (
			item_id, workspace_repository_id, link_type, external_id,
			external_url, title, state, author_name, detection_source
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'manual') RETURNING id
	`, itemID, req.WorkspaceRepositoryID, linkType, req.ExternalID,
		nullString(req.ExternalURL), nullString(req.Title), nullString(req.State), nullString(req.AuthorName)).Scan(&id)
	if err != nil {
		slog.Error("failed to create link", slog.String("component", "scm_item_links"), slog.Any("error", err))
		// Duplicate links are reported as a conflict.
		respondConflict(w, r, "Failed to create SCM link. It may already exist.")
		return
	}

	created, err := h.workflow.GetLink(r.Context(), int(id))
	if err != nil {
		slog.Error("failed to get created link", slog.String("component", "scm_item_links"), slog.Any("error", err))
		respondInternalError(w, r, fmt.Errorf("link created but failed to retrieve: %w", err))
		return
	}
	link := itemSCMLinkResponse(created)

	// Live-update publish (WI-484): the SCM-links detail section is separate from
	// the generic linked-items section, so announce the change for both.
	services.PublishItemChange(itemID)

	respondJSONCreated(w, struct {
		*ItemSCMLinkResponse
		Warnings []string `json:"warnings,omitempty"`
	}{link, warnings})
}

// getItemIDForLink looks up the item_id for a given SCM link ID
func (h *SCMItemLinksHandler) getItemIDForLink(linkID int) (int, error) {
	var itemID int
	err := h.db.QueryRow("SELECT item_id FROM item_scm_links WHERE id = ?", linkID).Scan(&itemID)
	return itemID, err
}

// DeleteItemSCMLink deletes an SCM link
func (h *SCMItemLinksHandler) DeleteItemSCMLink(w http.ResponseWriter, r *http.Request) {
	linkID, ok := requireIDParam(w, r, "linkId")
	if !ok {
		return
	}

	itemID, err := h.getItemIDForLink(linkID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondNotFound(w, r, "link")
		} else {
			respondInternalError(w, r, fmt.Errorf("failed to verify link: %w", err))
		}
		return
	}

	if !CheckItemPermission(w, r, repository.NewItemRepository(h.db), h.permissionService, itemID, models.PermissionItemEdit) {
		return
	}

	_, err = h.db.ExecWrite("DELETE FROM item_scm_links WHERE id = ?", linkID)
	if err != nil {
		slog.Error("failed to delete link", slog.String("component", "scm_item_links"), slog.Any("error", err))
		respondInternalError(w, r, err)
		return
	}

	// Live-update publish (WI-484): itemID captured before the delete.
	services.PublishItemChange(itemID)

	w.WriteHeader(http.StatusNoContent)
}

// RefreshItemSCMLink refreshes the details of an SCM link from the provider
func (h *SCMItemLinksHandler) RefreshItemSCMLink(w http.ResponseWriter, r *http.Request) {
	linkID, ok := requireIDParam(w, r, "linkId")
	if !ok {
		return
	}

	itemID, err := h.getItemIDForLink(linkID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondNotFound(w, r, "link")
		} else {
			respondInternalError(w, r, fmt.Errorf("failed to get link: %w", err))
		}
		return
	}

	if !CheckItemPermission(w, r, repository.NewItemRepository(h.db), h.permissionService, itemID, models.PermissionItemView) {
		return
	}
	itemWorkspaceID, err := repository.NewItemRepository(h.db).GetWorkspaceID(itemID)
	if err != nil {
		respondNotFound(w, r, "item")
		return
	}
	var linkWorkspaceID int
	if err := h.db.QueryRow(`
		SELECT wsc.workspace_id
		FROM item_scm_links isl
		JOIN workspace_repositories wr ON wr.id = isl.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		WHERE isl.id = ? AND `+repository.SCMNonPersonalWorkspaceSQL+`
	`, linkID).Scan(&linkWorkspaceID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondNotFound(w, r, "link")
		} else {
			respondInternalError(w, r, err)
		}
		return
	}
	if linkWorkspaceID != itemWorkspaceID {
		respondNotFound(w, r, "link")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// OAuth links require the requesting user's SCM credentials.
	var authMethod string
	_ = h.db.QueryRow(`
		SELECT sp.auth_method
		FROM item_scm_links isl
		JOIN workspace_repositories wr ON wr.id = isl.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE isl.id = ? AND `+repository.SCMNonPersonalWorkspaceSQL+`
	`, linkID).Scan(&authMethod)

	if authMethod == string(models.SCMAuthMethodOAuth) {
		user, ok := RequireAuth(w, r)
		if !ok {
			return
		}

		err = h.syncService.RefreshItemSCMLinkForUser(ctx, linkID, user.ID)
		if err != nil {
			if errors.Is(err, scm.ErrUserSCMNotConnected) {
				respondJSON(w, http.StatusForbidden, map[string]any{
					"error":   "scm_not_connected",
					"message": "You need to connect your SCM account to refresh this link",
				})
				return
			}
			slog.Error("failed to refresh link for user", slog.String("component", "scm_item_links"), slog.Any("error", err))
			respondInternalError(w, r, fmt.Errorf("failed to refresh link: %w", err))
			return
		}
	} else {
		err = h.syncService.RefreshItemSCMLink(ctx, linkID)
		if err != nil {
			slog.Error("failed to refresh link", slog.String("component", "scm_item_links"), slog.Any("error", err))
			respondInternalError(w, r, fmt.Errorf("failed to refresh link: %w", err))
			return
		}
	}

	updated, err := h.workflow.GetLink(r.Context(), linkID)
	if err != nil {
		respondInternalError(w, r, fmt.Errorf("failed to retrieve updated link: %w", err))
		return
	}
	link := itemSCMLinkResponse(updated)

	// Live-update publish (WI-484): a refreshed link (e.g. PR state change) is a
	// visible SCM-section change.
	services.PublishItemChange(itemID)

	respondJSONOK(w, link)
}

// SyncWorkspaceRepository triggers a manual sync for a repository
func (h *SCMItemLinksHandler) SyncWorkspaceRepository(w http.ResponseWriter, r *http.Request) {
	repoID, ok := requireIDParam(w, r, "repoId")
	if !ok {
		return
	}

	var err error

	var workspaceID int
	err = h.db.QueryRow(`
		SELECT wsc.workspace_id FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wr.workspace_scm_connection_id = wsc.id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE wr.id = ? AND wr.is_active = true AND `+repository.SCMConnectionUsableSQL+`
	`, repoID).Scan(&workspaceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondNotFound(w, r, "repository")
		} else {
			respondInternalError(w, r, fmt.Errorf("failed to verify repository: %w", err))
		}
		return
	}

	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}
	hasPermission, err := h.permissionService.HasWorkspacePermission(user.ID, workspaceID, models.PermissionWorkspaceAdmin)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !hasPermission {
		respondForbidden(w, r)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	err = h.syncService.SyncRepository(ctx, repoID)
	if err != nil {
		slog.Error("failed to sync repository", slog.String("component", "scm_item_links"), slog.Any("error", err))
		respondInternalError(w, r, fmt.Errorf("failed to sync repository: %w", err))
		return
	}

	respondJSONOK(w, map[string]any{
		"success": true,
		"message": "Repository sync completed",
	})
}

// ListReleaseCandidates returns tags/releases that can be attached to a milestone.
func (h *SCMItemLinksHandler) ListReleaseCandidates(w http.ResponseWriter, r *http.Request) {
	repoID, ok := requireIDParam(w, r, "repoId")
	if !ok {
		return
	}
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}
	var workspaceID int
	err := h.db.QueryRow(`
		SELECT wsc.workspace_id FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wr.workspace_scm_connection_id = wsc.id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE wr.id = ? AND wr.is_active = true AND `+repository.SCMConnectionUsableSQL+`
	`, repoID).Scan(&workspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		respondNotFound(w, r, "repository")
		return
	}
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if !RequireWorkspacePermission(w, r, user.ID, workspaceID, models.PermissionItemView, h.permissionService) {
		return
	}
	candidates, err := h.syncService.ListReleaseCandidates(r.Context(), repoID, user.ID)
	if err != nil {
		respondBadRequest(w, r, "Failed to load tags and releases: "+err.Error())
		return
	}
	respondJSONOK(w, candidates)
}

// GetWorkspaceRepositoriesForItem returns repositories available for linking to an item
func (h *SCMItemLinksHandler) GetWorkspaceRepositoriesForItem(w http.ResponseWriter, r *http.Request) {
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	repositories, err := h.workflow.ListRepositories(r.Context(), user.ID, services.ItemReference{ID: itemID})
	if err != nil {
		h.respondWorkflowError(w, r, err)
		return
	}
	respondJSONOK(w, repositories)
}

// CreateBranchForItem creates a branch (and optionally a draft PR) for an item
func (h *SCMItemLinksHandler) CreateBranchForItem(w http.ResponseWriter, r *http.Request) {
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[CreateBranchForItemRequest](w, r)
	if !ok {
		return
	}

	result, err := h.workflow.CreateBranch(r.Context(), user.ID, services.ItemReference{ID: itemID}, scm.ItemBranchRequest{
		WorkspaceRepositoryID: req.WorkspaceRepositoryID,
		BranchName:            req.BranchName,
		BaseBranch:            req.BaseBranch,
		CreatePR:              req.CreatePR,
		PRTitle:               req.PRTitle,
		PRBody:                req.PRBody,
		ItemURL:               func(workspaceID, itemID int) string { return utils.PublicItemURL(r, workspaceID, itemID) },
	})
	if err != nil {
		h.respondWorkflowError(w, r, err)
		return
	}

	if req.CreatePR && result.PRURL == "" {
		message := "Branch created but failed to create pull request"
		for _, warning := range result.Warnings {
			if strings.Contains(warning, "already exists") {
				message = "Branch created but a pull request already exists for this branch"
				break
			}
		}
		respondJSON(w, http.StatusPartialContent, map[string]any{
			"branch_url": result.BranchURL,
			"link_id":    result.LinkID,
			"error":      message,
		})
		return
	}

	respondJSONCreated(w, CreateBranchForItemResponse{
		BranchURL: result.BranchURL,
		LinkID:    result.LinkID,
		PRURL:     result.PRURL,
		PRNumber:  result.PRNumber,
		PRLinkID:  result.PRLinkID,
	})
}

// CreatePRFromBranchRequest represents a request to create a PR from an existing branch link
type CreatePRFromBranchRequest struct {
	PRTitle    string `json:"pr_title,omitempty"`
	PRBody     string `json:"pr_body,omitempty"`
	BaseBranch string `json:"base_branch,omitempty"`
}

// CreatePRFromBranchResponse represents the response from creating a PR from a branch
type CreatePRFromBranchResponse struct {
	PRURL    string               `json:"pr_url"`
	PRNumber int                  `json:"pr_number"`
	PRLink   *ItemSCMLinkResponse `json:"pr_link"`
}

// CreatePRFromBranch creates a pull request from an existing branch link
func (h *SCMItemLinksHandler) CreatePRFromBranch(w http.ResponseWriter, r *http.Request) {
	linkID, ok := requireIDParam(w, r, "linkId")
	if !ok {
		return
	}
	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[CreatePRFromBranchRequest](w, r)
	if !ok {
		return
	}

	result, err := h.workflow.CreatePullRequest(r.Context(), user.ID, linkID, scm.ItemPullRequestRequest{
		PRTitle:    req.PRTitle,
		PRBody:     req.PRBody,
		BaseBranch: req.BaseBranch,
		ItemURL:    func(workspaceID, itemID int) string { return utils.PublicItemURL(r, workspaceID, itemID) },
	})
	if err != nil {
		h.respondWorkflowError(w, r, err)
		return
	}

	respondJSONCreated(w, CreatePRFromBranchResponse{
		PRURL:    result.PRURL,
		PRNumber: result.PRNumber,
		PRLink:   itemSCMLinkResponse(result.PRLink),
	})
}

// respondWorkflowError maps item SCM workflow failures onto this surface's
// error shapes.
func (h *SCMItemLinksHandler) respondWorkflowError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, scm.ErrUserSCMNotConnected):
		respondJSON(w, http.StatusForbidden, map[string]any{
			"error":   "scm_not_connected",
			"message": "You need to connect your SCM account before creating branches or PRs",
		})
	case errors.Is(err, repository.ErrNotFound):
		respondNotFound(w, r, "item")
	case errors.Is(err, scm.ErrItemSCMRepositoryNotFound):
		respondNotFound(w, r, "repository")
	case errors.Is(err, scm.ErrItemSCMLinkNotFound):
		respondNotFound(w, r, "link")
	case errors.Is(err, scm.ErrItemSCMRepositoryRequired), errors.Is(err, scm.ErrItemSCMBranchNameRequired):
		respondValidationError(w, r, err.Error())
	case errors.Is(err, scm.ErrItemSCMNotBranchLink):
		respondValidationError(w, r, "Can only create a PR from a branch link")
	case errors.Is(err, scm.ErrItemSCMBranchExists):
		respondConflict(w, r, "A branch with this name already exists")
	case errors.Is(err, scm.ErrAlreadyExists):
		respondConflict(w, r, "A pull request already exists for this branch")
	default:
		slog.Error("item SCM workflow failed", slog.String("component", "scm_item_links"), slog.Any("error", err))
		respondInternalError(w, r, err)
	}
}

func itemSCMLinkResponse(link *models.ItemSCMLink) *ItemSCMLinkResponse {
	if link == nil {
		return nil
	}
	return &ItemSCMLinkResponse{
		ID:                    link.ID,
		ItemID:                link.ItemID,
		WorkspaceRepositoryID: link.WorkspaceRepositoryID,
		LinkType:              string(link.LinkType),
		ExternalID:            link.ExternalID,
		ExternalURL:           link.ExternalURL,
		Title:                 link.Title,
		State:                 string(link.State),
		AuthorExternalID:      link.AuthorExternalID,
		AuthorName:            link.AuthorName,
		DetectionSource:       link.DetectionSource,
		CreatedAt:             link.CreatedAt,
		UpdatedAt:             link.UpdatedAt,
		RepositoryName:        link.RepositoryName,
		RepositoryURL:         link.RepositoryURL,
		ProviderType:          string(link.ProviderType),
	}
}

// GetSCMConnectionStatus returns the user's SCM connection status for an item's workspace
func (h *SCMItemLinksHandler) GetSCMConnectionStatus(w http.ResponseWriter, r *http.Request) {
	itemID, ok := requireIDParam(w, r, "id")
	if !ok {
		return
	}

	var err error

	user, ok := RequireAuth(w, r)
	if !ok {
		return
	}

	if !CheckItemPermission(w, r, repository.NewItemRepository(h.db), h.permissionService, itemID, models.PermissionItemView) {
		return
	}

	// Get the workspace for this item
	workspaceID, err := repository.NewItemRepository(h.db).GetWorkspaceID(itemID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			respondNotFound(w, r, "item")
		} else {
			respondInternalError(w, r, fmt.Errorf("failed to get item: %w", err))
		}
		return
	}

	// Get all OAuth SCM providers connected to this workspace and user's connection status
	rows, err := h.db.Query(`
		SELECT
			sp.id, sp.name, sp.provider_type, sp.slug, sp.auth_method,
			CASE WHEN ut.id IS NOT NULL THEN 1 ELSE 0 END as user_connected,
			ut.scm_username
		FROM workspace_scm_connections wsc
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		LEFT JOIN user_scm_oauth_tokens ut ON ut.scm_provider_id = sp.id AND ut.user_id = ?
		WHERE wsc.workspace_id = ? AND `+repository.SCMConnectionUsableSQL+`
		ORDER BY sp.name
	`, user.ID, workspaceID)
	if err != nil {
		respondInternalError(w, r, fmt.Errorf("failed to get connection status: %w", err))
		return
	}
	defer func() { _ = rows.Close() }()

	type ProviderConnectionStatus struct {
		ProviderID    int                    `json:"provider_id"`
		ProviderName  string                 `json:"provider_name"`
		ProviderType  models.SCMProviderType `json:"provider_type"`
		ProviderSlug  string                 `json:"provider_slug"`
		AuthMethod    models.SCMAuthMethod   `json:"auth_method"`
		UserConnected bool                   `json:"user_connected"`
		SCMUsername   string                 `json:"scm_username,omitempty"`
	}

	providers := []ProviderConnectionStatus{}
	allConnected := true
	hasOAuthProvider := false

	for rows.Next() {
		var p ProviderConnectionStatus
		var userConnected int
		var scmUsername sql.NullString

		err := rows.Scan(
			&p.ProviderID, &p.ProviderName, &p.ProviderType, &p.ProviderSlug, &p.AuthMethod,
			&userConnected, &scmUsername,
		)
		if err != nil {
			continue
		}

		p.UserConnected = userConnected == 1
		p.SCMUsername = scmUsername.String

		// For OAuth providers, track if user is connected
		if p.AuthMethod == models.SCMAuthMethodOAuth {
			hasOAuthProvider = true
			if !p.UserConnected {
				allConnected = false
			}
		}

		providers = append(providers, p)
	}
	if err := rows.Err(); err != nil {
		respondInternalError(w, r, err)
		return
	}

	// Check if any repositories are linked to this workspace
	var repoCount int
	_ = h.db.QueryRow(`
		SELECT COUNT(*) FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE wsc.workspace_id = ? AND wr.is_active = true AND `+repository.SCMConnectionUsableSQL+`
	`, workspaceID).Scan(&repoCount)

	// Extract provider info for the OAuth connect prompt
	var providerSlug, providerName string
	for _, p := range providers {
		if p.AuthMethod == models.SCMAuthMethodOAuth && !p.UserConnected {
			providerSlug = p.ProviderSlug
			providerName = p.ProviderName
			break
		}
	}
	// Fallback to first provider if all connected
	if providerSlug == "" && len(providers) > 0 {
		providerSlug = providers[0].ProviderSlug
		providerName = providers[0].ProviderName
	}

	connected := allConnected || !hasOAuthProvider

	respondJSONOK(w, map[string]any{
		"providers":          providers,
		"user_connected":     connected,
		"connected":          connected,
		"has_oauth_provider": hasOAuthProvider,
		"has_repositories":   repoCount > 0,
		"provider_slug":      providerSlug,
		"provider_name":      providerName,
	})
}
