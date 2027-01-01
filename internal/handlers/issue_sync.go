package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/scm"
	"windshift/internal/services"
	"windshift/internal/validation"
)

// issueSyncWebhookProvisioner provisions the managed inbound webhook for a
// linked repository and refreshes its subscriptions. Implemented by
// SCMItemLinksHandler.
type issueSyncWebhookProvisioner interface {
	EnsureManagedWebhook(ctx context.Context, repoID int) error
	RefreshManagedWebhookEvents(ctx context.Context, repoID int) error
}

// IssueSyncHandler handles issue sync configuration endpoints.
type IssueSyncHandler struct {
	issueSyncService   *scm.IssueSyncService
	permissionService  *services.PermissionService
	auditor            *logger.Auditor
	syncConfigChanged  func()
	webhookProvisioner issueSyncWebhookProvisioner
}

// NewIssueSyncHandler creates a new IssueSyncHandler.
func NewIssueSyncHandler(issueSyncService *scm.IssueSyncService, permService *services.PermissionService, auditor *logger.Auditor) *IssueSyncHandler {
	return &IssueSyncHandler{
		issueSyncService:  issueSyncService,
		permissionService: permService,
		auditor:           auditor,
	}
}

func (h *IssueSyncHandler) SetSyncConfigChanged(callback func()) {
	h.syncConfigChanged = callback
}

// SetWebhookProvisioner connects managed-hook provisioning. A nil provisioner
// leaves issue sync on polling-only mode.
func (h *IssueSyncHandler) SetWebhookProvisioner(provisioner issueSyncWebhookProvisioner) {
	h.webhookProvisioner = provisioner
}

func decodeSyncConfig(w http.ResponseWriter, r *http.Request, req *models.IssueSyncConfigRequest) bool {
	body, fields, ok := decodeJSONWithFields[json.RawMessage](w, r)
	if !ok {
		return false
	}
	if err := json.Unmarshal(body, req); err != nil {
		var fieldErr *json.UnmarshalTypeError
		if errors.As(err, &fieldErr) && fieldErr.Field != "" {
			respondValidationError(w, r, fieldErr.Field+": invalid value type")
		} else {
			respondBadRequest(w, r, "Invalid request body")
		}
		return false
	}
	if _, present := fields["workspace_repository_id"]; present && req.WorkspaceRepositoryID <= 0 {
		respondValidationError(w, r, "workspace_repository_id must be positive")
		return false
	}
	for _, field := range []string{"status_mapping", "reverse_status_mapping", "label_mappings", "filter_labels", "item_type_rules", "item_type_status_mappings", "assignee_mappings", "milestone_mappings"} {
		if string(fields[field]) == "null" {
			respondValidationError(w, r, field+": expected a JSON string")
			return false
		}
	}
	return true
}

func respondSyncConfigError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, scm.ErrRateLimited) {
		respondTooManyRequests(w, r, "The provider rate limit was reached. Retry after the limit resets.")
		return
	}
	if errors.Is(err, scm.ErrSyncTargetUnavailable) {
		respondNotFound(w, r, "issue sync target")
		return
	}
	var invalid *validation.ValidationError
	if errors.As(err, &invalid) {
		respondValidationError(w, r, invalid.Error())
		return
	}
	respondInternalError(w, r, err)
}

// requireAuthWorkspaceID authenticates the request and parses the "id" path
// value as a workspace ID. Returns the user, workspace ID, and true on success;
// writes an error response and returns zero values/false on failure.
func (h *IssueSyncHandler) requireAuthWorkspaceID(w http.ResponseWriter, r *http.Request) (*models.User, int, bool) {
	user, ok := RequireAuth(w, r)
	if !ok {
		return nil, 0, false
	}

	workspaceID, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		respondInvalidID(w, r, "id")
		return nil, 0, false
	}

	return user, workspaceID, true
}

// requireSyncConfig authenticates the request, parses the workspace ID, and loads
// the issue sync configuration. Returns the user, config and true on success;
// writes an error response and returns nil/false on failure.
func (h *IssueSyncHandler) requireSyncConfig(w http.ResponseWriter, r *http.Request) (*models.User, *models.IssueSyncConfig, bool) {
	user, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return nil, nil, false
	}

	config, err := h.issueSyncService.GetSyncConfigForWorkspace(r.Context(), workspaceID)
	if err != nil {
		respondInternalError(w, r, err)
		return nil, nil, false
	}
	if config == nil {
		respondNotFound(w, r, "issue sync config")
		return nil, nil, false
	}

	return user, config, true
}

// GetSyncConfig returns the issue sync configuration for a workspace.
func (h *IssueSyncHandler) GetSyncConfig(w http.ResponseWriter, r *http.Request) {
	_, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	config, err := h.issueSyncService.GetSyncConfigForWorkspace(r.Context(), workspaceID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	if config == nil {
		respondJSONOK(w, nil)
		return
	}

	respondJSONOK(w, config)
}

// Preflight checks a draft without saving it or provisioning hooks.
func (h *IssueSyncHandler) Preflight(w http.ResponseWriter, r *http.Request) {
	_, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	var req models.IssueSyncConfigRequest
	if !ok || !decodeSyncConfig(w, r, &req) {
		return
	}
	capabilities, err := h.issueSyncService.PreflightIssueSync(r.Context(), workspaceID, req)
	if err != nil {
		respondSyncConfigError(w, r, err)
		return
	}
	respondJSONOK(w, capabilities)
}

// CreateSyncConfig creates a new issue sync configuration.
func (h *IssueSyncHandler) CreateSyncConfig(w http.ResponseWriter, r *http.Request) {
	user, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	var req models.IssueSyncConfigRequest
	if !decodeSyncConfig(w, r, &req) {
		return
	}

	config, err := h.issueSyncService.CreateSyncConfig(r.Context(), workspaceID, user.ID, req)
	if err != nil {
		if errors.Is(err, scm.ErrSyncConfigExists) {
			respondConflict(w, r, "issue sync config already exists for this workspace")
			return
		}
		respondSyncConfigError(w, r, err)
		return
	}

	if h.syncConfigChanged != nil {
		h.syncConfigChanged()
	}
	h.afterSyncConfigSaved(r.Context(), config, true)
	h.audit(r, user, logger.ActionIssueSyncConfigCreate, config)
	respondJSONCreated(w, config)
}

// UpdateSyncConfig updates an existing issue sync configuration.
func (h *IssueSyncHandler) UpdateSyncConfig(w http.ResponseWriter, r *http.Request) {
	user, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	var req models.IssueSyncConfigRequest
	if !decodeSyncConfig(w, r, &req) {
		return
	}

	// Find the existing config
	config, err := h.issueSyncService.GetSyncConfigForWorkspace(r.Context(), workspaceID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if config == nil {
		respondNotFound(w, r, "issue sync config")
		return
	}

	updated, err := h.issueSyncService.UpdateSyncConfig(r.Context(), config, req)
	if err != nil {
		respondSyncConfigError(w, r, err)
		return
	}

	if h.syncConfigChanged != nil {
		h.syncConfigChanged()
	}
	wasEnabled := config.SyncEnabled
	isEnabled := updated.SyncEnabled
	h.afterSyncConfigSaved(r.Context(), updated, !wasEnabled && isEnabled)
	if wasEnabled && !isEnabled {
		h.refreshWebhookEvents(r.Context(), updated)
	}
	h.audit(r, user, logger.ActionIssueSyncConfigUpdate, updated)
	respondJSONOK(w, updated)
}

// afterSyncConfigSaved provisions the managed webhook once when sync is
// enabled and starts the initial import. Provisioning failures do not fail the
// save: polling alone remains a valid mode and the error is surfaced in the
// sync status instead of being retried on every poll.
func (h *IssueSyncHandler) afterSyncConfigSaved(ctx context.Context, config *models.IssueSyncConfig, started bool) {
	if config == nil || !config.SyncEnabled {
		return
	}
	if caps := config.Capabilities; h.webhookProvisioner != nil && caps != nil {
		if caps.Webhook == scm.AccessAllowed || caps.Webhook == scm.AccessUnknown {
			err := h.webhookProvisioner.EnsureManagedWebhook(ctx, config.WorkspaceRepositoryID)
			switch {
			case err == nil:
				caps.Webhook = scm.AccessAllowed
			case errors.Is(err, ErrWebhookCallbackUnavailable):
				caps.Webhook = scm.NoWebhookCallback
			case errors.Is(err, scm.ErrForbidden), errors.Is(err, scm.ErrNotFound), errors.Is(err, ErrManagedWebhookUnsupported):
				caps.Webhook = scm.AccessDenied
			default:
				caps.Webhook = scm.WebhookUnavailable
			}
		}
		var recordedErr error
		switch caps.Webhook {
		case scm.NoWebhookCallback:
			recordedErr = ErrWebhookCallbackUnavailable
		case scm.AccessDenied:
			recordedErr = errors.New("polling only: grant the workspace connection permission to manage repository webhooks, then save again")
		case scm.WebhookUnavailable:
			recordedErr = errors.New("polling only: webhook setup was unavailable. Check the provider and callback URL, then save again")
		}
		if provisionErr := h.issueSyncService.RecordWebhookProvisioning(ctx, config.WorkspaceRepositoryID, recordedErr); provisionErr != nil {
			slog.Warn("record issue sync webhook provisioning", slog.Any("error", provisionErr))
		}
	}
	if started {
		// The import outlives the request but must keep its cancellation
		// values out of the scheduling decision; the timeout bounds the run.
		base := context.WithoutCancel(ctx)
		go h.runInitialImport(base, config.ID)
	}
}

// refreshWebhookEvents drops or restores issue subscriptions after a config is
// deleted or disabled. Failures are logged; the next rotation reconciles.
func (h *IssueSyncHandler) refreshWebhookEvents(ctx context.Context, config *models.IssueSyncConfig) {
	if h.webhookProvisioner == nil || config == nil {
		return
	}
	if err := h.webhookProvisioner.RefreshManagedWebhookEvents(ctx, config.WorkspaceRepositoryID); err != nil {
		slog.Warn("refresh issue sync webhook subscriptions",
			slog.Int("workspace_repository_id", config.WorkspaceRepositoryID), slog.Any("error", err))
	}
}

// recordWebhookHealth stores a successful provisioning state after a config is
// removed so a stale failure does not outlive the configuration.
func (h *IssueSyncHandler) recordWebhookHealth(ctx context.Context, config *models.IssueSyncConfig) {
	if config == nil {
		return
	}
	if err := h.issueSyncService.RecordWebhookProvisioning(ctx, config.WorkspaceRepositoryID, nil); err != nil {
		slog.Warn("record issue sync webhook health", slog.Any("error", err))
	}
}

func (h *IssueSyncHandler) runInitialImport(base context.Context, configID int) {
	ctx, cancel := context.WithTimeout(base, 10*time.Minute)
	defer cancel()
	if err := h.issueSyncService.TriggerSync(ctx, configID); err != nil && !errors.Is(err, scm.ErrSyncInProgress) {
		slog.Error("initial issue sync failed", slog.Int("config_id", configID), slog.Any("error", err))
	}
}

// DeleteSyncConfig deletes an issue sync configuration and unlinks items.
func (h *IssueSyncHandler) DeleteSyncConfig(w http.ResponseWriter, r *http.Request) {
	user, config, ok := h.requireSyncConfig(w, r)
	if !ok {
		return
	}

	if err := h.issueSyncService.DeleteSyncConfig(r.Context(), config.ID); err != nil {
		respondInternalError(w, r, err)
		return
	}

	if h.syncConfigChanged != nil {
		h.syncConfigChanged()
	}
	h.refreshWebhookEvents(r.Context(), config)
	h.recordWebhookHealth(r.Context(), config)
	h.audit(r, user, logger.ActionIssueSyncConfigDelete, config)
	w.WriteHeader(http.StatusNoContent)
}

// TriggerSync triggers an immediate sync for the workspace's issue sync config.
func (h *IssueSyncHandler) TriggerSync(w http.ResponseWriter, r *http.Request) {
	user, config, ok := h.requireSyncConfig(w, r)
	if !ok {
		return
	}

	if err := h.issueSyncService.TriggerManualSync(r.Context(), config.ID); err != nil {
		if errors.Is(err, scm.ErrRateLimited) {
			respondTooManyRequests(w, r, "The provider rate limit was reached. Check sync status for the retry time.")
			return
		}
		if errors.Is(err, scm.ErrSyncInProgress) {
			respondConflict(w, r, "Issue sync is already running for this workspace")
			return
		}
		respondSyncConfigError(w, r, err)
		return
	}

	h.audit(r, user, logger.ActionIssueSyncTrigger, config)
	respondJSONOK(w, map[string]string{"status": "ok"})
}

func (h *IssueSyncHandler) audit(r *http.Request, user *models.User, action string, config *models.IssueSyncConfig) {
	if h.auditor == nil || user == nil || config == nil {
		return
	}
	h.auditor.LogWithDetails(r, user, action, logger.ResourceIssueSyncConfig, &config.ID, config.RepositoryName, map[string]any{
		"workspace_id":            config.WorkspaceID,
		"workspace_repository_id": config.WorkspaceRepositoryID,
		"sync_enabled":            config.SyncEnabled,
		"sync_comments":           config.SyncComments,
		"label_sync_mode":         config.LabelSyncMode,
		"default_item_type_id":    config.DefaultItemTypeID,
		"default_priority_id":     config.DefaultPriorityID,
	})
}

// GetSyncStatus returns the sync status for the workspace's config.
func (h *IssueSyncHandler) GetSyncStatus(w http.ResponseWriter, r *http.Request) {
	_, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	config, err := h.issueSyncService.GetSyncConfigForWorkspace(r.Context(), workspaceID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if config == nil {
		respondJSONOK(w, map[string]any{"configured": false})
		return
	}

	response := map[string]any{
		"configured":               true,
		"running":                  h.issueSyncService.SyncRunning(config.ID),
		"sync_enabled":             config.SyncEnabled,
		"last_sync_at":             config.LastFullSyncAt,
		"last_sync_error":          config.LastSyncError,
		"last_sync_warning":        config.LastSyncWarning,
		"synced_item_count":        config.SyncedItemCount,
		"polling_interval_seconds": int(scm.IssueSyncPollInterval.Seconds()),
		"sync_mode":                "polling",
	}
	if config.Progress.Phase != "" {
		response["progress"] = config.Progress
	}
	if state, err := h.issueSyncService.GetWebhookState(r.Context(), config.WorkspaceRepositoryID); err == nil {
		response["provider_type"] = state.ProviderType
		response["webhook"] = state
		if state.Managed && state.Configured && state.Active && state.Subscribed {
			response["sync_mode"] = "webhook+polling"
		}
	} else {
		slog.Warn("load issue sync webhook state", slog.Any("error", err))
	}
	respondJSONOK(w, response)
}

// GetSyncedItems keeps the array response and reports the total in X-Total-Count.
func (h *IssueSyncHandler) GetSyncedItems(w http.ResponseWriter, r *http.Request) {
	_, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	page, size := 1, 25
	query := r.URL.Query()
	if raw := query.Get("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > scm.MaxSyncedItemsPageSize {
			respondBadRequest(w, r, "page_size must be between 1 and 100")
			return
		}
		size = n
	}
	if raw := query.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n-1 > math.MaxInt/size {
			respondBadRequest(w, r, "invalid page")
			return
		}
		page = n
	}
	config, err := h.issueSyncService.GetSyncConfigForWorkspace(r.Context(), workspaceID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	if config == nil {
		w.Header().Set("X-Total-Count", "0")
		respondJSONOK(w, []any{})
		return
	}

	items, err := h.issueSyncService.GetSyncedItems(r.Context(), config, size, (page-1)*size)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}

	w.Header().Set("X-Total-Count", strconv.Itoa(config.SyncedItemCount))
	respondJSONOK(w, items)
}

// requireRepoIDParam parses and returns the required "repository_id" query
// parameter. On failure it writes an error response and returns 0, false.
func requireRepoIDParam(w http.ResponseWriter, r *http.Request) (int, bool) {
	repoIDStr := r.URL.Query().Get("repository_id")
	if repoIDStr == "" {
		respondValidationError(w, r, "repository_id query parameter required")
		return 0, false
	}
	repoID, err := strconv.Atoi(repoIDStr)
	if err != nil {
		respondValidationError(w, r, "invalid repository_id")
		return 0, false
	}
	return repoID, true
}

// GetGitHubLabels fetches labels from the linked GitHub repo for the mapping UI.
func (h *IssueSyncHandler) GetGitHubLabels(w http.ResponseWriter, r *http.Request) {
	_, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	repoID, ok := requireRepoIDParam(w, r)
	if !ok {
		return
	}

	labels, err := h.issueSyncService.GetGitHubLabels(r.Context(), workspaceID, repoID)
	if err != nil {
		if errors.Is(err, scm.ErrRepositoryNotInWorkspace) {
			respondNotFound(w, r, "repository")
			return
		}
		respondSyncConfigError(w, r, err)
		return
	}

	respondJSONOK(w, labels)
}

// GetGitHubMilestones fetches milestones from the linked GitHub repo for the mapping UI.
func (h *IssueSyncHandler) GetGitHubMilestones(w http.ResponseWriter, r *http.Request) {
	_, workspaceID, ok := h.requireAuthWorkspaceID(w, r)
	if !ok {
		return
	}

	repoID, ok := requireRepoIDParam(w, r)
	if !ok {
		return
	}

	milestones, err := h.issueSyncService.GetGitHubMilestones(r.Context(), workspaceID, repoID)
	if err != nil {
		if errors.Is(err, scm.ErrRepositoryNotInWorkspace) {
			respondNotFound(w, r, "repository")
			return
		}
		respondSyncConfigError(w, r, err)
		return
	}

	respondJSONOK(w, milestones)
}
