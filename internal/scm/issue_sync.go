package scm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"windshift/internal/database"
	"windshift/internal/itemevents"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/sso"
)

// IssueSyncService reconciles remote issues into Windshift items. It is
// provider-agnostic; GitHub and Forgejo/Gitea implement the issue surface.
type IssueSyncService struct {
	workspaceUsers    *services.WorkspaceUserResolver
	httpClients       *HTTPClientPool
	callbackAvailable bool
	db                database.Database
	encryption        *sso.SecretEncryption
	issueLocks        [issueLockCount]sync.Mutex
	configMu          sync.Mutex
	configLocks       map[int]bool
	userService       interface {
		GetByID(int) (*models.User, error)
	}
}

func (s *IssueSyncService) SetWorkspaceUsers(users *services.WorkspaceUserResolver) {
	s.workspaceUsers = users
}

// SetUserService sets the user service for looking up comment authors.
func (s *IssueSyncService) SetUserService(us interface {
	GetByID(int) (*models.User, error)
}) {
	s.userService = us
}

// NewIssueSyncService creates a new IssueSyncService.
func NewIssueSyncService(db database.Database, encryption *sso.SecretEncryption, pools ...*HTTPClientPool) *IssueSyncService {
	return &IssueSyncService{
		db:          db,
		encryption:  encryption,
		httpClients: clientPoolOrNew(pools),
		configLocks: make(map[int]bool),
	}
}

// tryLockConfig serializes scheduled and manual runs for one configuration
// without blocking runs for other repositories. The boolean reports whether the
// lock was acquired.
func (s *IssueSyncService) tryLockConfig(configID int) (func(), bool) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if s.configLocks[configID] {
		return nil, false
	}
	s.configLocks[configID] = true
	return func() {
		s.configMu.Lock()
		delete(s.configLocks, configID)
		s.configMu.Unlock()
	}, true
}

// SyncRunning distinguishes a live poll from a persisted, resumable cursor.
func (s *IssueSyncService) SyncRunning(configID int) bool {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	return s.configLocks[configID]
}

func (s *IssueSyncService) HasEnabledSyncConfig(ctx context.Context) (bool, error) {
	var enabled bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM issue_sync_configs isc
			JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
			JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
			JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
			WHERE isc.sync_enabled = ? AND wr.is_active = ? AND wsc.enabled = ? AND `+repository.SCMWorkspaceEligibilitySQL+`
		)
	`, true, true, true).Scan(&enabled)
	if err != nil {
		return false, fmt.Errorf("check enabled issue sync configs: %w", err)
	}
	return enabled, nil
}

// SyncAll takes one turn per repository before returning to the first.
func (s *IssueSyncService) SyncAll(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT isc.id
		FROM issue_sync_configs isc
		JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE isc.sync_enabled = ?
		  AND wr.is_active = ?
		  AND wsc.enabled = ?
		  AND `+repository.SCMWorkspaceEligibilitySQL+`
		ORDER BY isc.id
	`, true, true, true)
	if err != nil {
		return fmt.Errorf("query issue sync configs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("scan issue sync config: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate issue sync configs: %w", err)
	}

	return s.runSyncJobs(ctx, ids, scheduledSync)
}

// issueSyncOverlap widens the incremental window so records whose remote
// timestamp resolution is coarser than ours are not skipped. Replayed records
// are idempotent because each item is compared by its own updated_at.
const issueSyncOverlap = time.Minute

func sinceCutoff(checkpoint *time.Time) *time.Time {
	if checkpoint == nil {
		return nil
	}
	cutoff := checkpoint.Add(-issueSyncOverlap)
	return &cutoff
}

// SyncIssueByNumber reconciles one remote issue into its configured item type.
// Webhook deliveries use it so a single edit costs one issue read plus its
// comment thread instead of a repository-wide sweep. It is a no-op when the
// repository has no enabled issue sync config.
func (s *IssueSyncService) SyncIssueByNumber(ctx context.Context, workspaceRepositoryID, issueNumber int) error {
	config, repoName, connectionID, err := s.loadConfigForRepository(ctx, workspaceRepositoryID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if config == nil {
		return nil
	}
	if err := s.validateSyncRun(ctx, config); err != nil {
		return s.recordSyncError(config.ID, err)
	}
	s.clearSyncWarning(config.ID)

	parts := strings.SplitN(repoName, "/", 2)
	if len(parts) != 2 {
		return s.recordSyncError(config.ID, fmt.Errorf("invalid repository name: %s", repoName))
	}

	issueProvider, err := s.issueProvider(ctx, connectionID)
	if err != nil {
		return s.recordSyncError(config.ID, err)
	}

	issue, err := issueProvider.GetIssue(ctx, parts[0], parts[1], issueNumber)
	if errors.Is(err, ErrNotFound) {
		// A deleted remote issue cannot be updated; the next full poll
		// reconciles any linked item's disappearance policy.
		return nil
	}
	if err != nil {
		return s.recordSyncError(config.ID, fmt.Errorf("get issue #%d: %w", issueNumber, err))
	}
	if issue.IsPullRequest {
		return nil
	}
	if !issueMatchesFilter(config, issue) {
		return nil
	}

	if err := s.syncIssue(ctx, issueProvider, config, parts[0], parts[1], issue, true, false, config.SyncComments); err != nil {
		return s.recordSyncError(config.ID, err)
	}
	return nil
}

// loadConfigForRepository loads the enabled issue sync config for a linked
// repository. It returns a nil config when sync is disabled.
func (s *IssueSyncService) loadConfigForRepository(ctx context.Context, workspaceRepositoryID int) (config *models.IssueSyncConfig, repoName string, connectionID int, err error) {
	config = &models.IssueSyncConfig{}
	var lastSync sql.NullTime
	var lastError sql.NullString
	var lastWarning sql.NullString
	var defaultItemType, defaultPriority sql.NullInt64

	err = s.db.QueryRowContext(ctx, `
		SELECT isc.id, isc.workspace_repository_id, isc.sync_enabled,
			   isc.status_mapping, isc.reverse_status_mapping,
			   isc.label_sync_mode, isc.label_mappings, isc.filter_labels,
			   isc.item_type_rules, isc.item_type_status_mappings,
			   isc.assignee_mappings, isc.milestone_mappings,
			   isc.default_item_type_id, isc.default_priority_id, isc.sync_comments,
			   isc.last_full_sync_at, isc.last_sync_error, isc.last_sync_warning,
			   wr.repository_name, wr.workspace_scm_connection_id,
			   wsc.workspace_id
		FROM issue_sync_configs isc
		JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE isc.workspace_repository_id = ? AND isc.sync_enabled = ?
		  AND wr.is_active = ? AND wsc.enabled = ?
		  AND `+repository.SCMWorkspaceEligibilitySQL+`
	`, workspaceRepositoryID, true, true, true).Scan(
		&config.ID, &config.WorkspaceRepositoryID, &config.SyncEnabled,
		&config.StatusMapping, &config.ReverseStatusMapping,
		&config.LabelSyncMode, &config.LabelMappings, &config.FilterLabels,
		&config.ItemTypeRules, &config.ItemTypeStatusMappings,
		&config.AssigneeMappings, &config.MilestoneMappings,
		&defaultItemType, &defaultPriority, &config.SyncComments,
		&lastSync, &lastError, &lastWarning,
		&repoName, &connectionID, &config.WorkspaceID,
	)
	if err != nil {
		return nil, "", 0, err
	}
	if lastSync.Valid {
		config.LastFullSyncAt = &lastSync.Time
	}
	if lastError.Valid {
		config.LastSyncError = lastError.String
	}
	if lastWarning.Valid {
		config.LastSyncWarning = lastWarning.String
	}
	if defaultItemType.Valid {
		v := int(defaultItemType.Int64)
		config.DefaultItemTypeID = &v
	}
	if defaultPriority.Valid {
		v := int(defaultPriority.Int64)
		config.DefaultPriorityID = &v
	}
	return config, repoName, connectionID, nil
}

// issueMatchesFilter accepts an issue when at least one configured label is
// present, ignoring case. An unfiltered config accepts every issue.
func issueMatchesFilter(config *models.IssueSyncConfig, issue *Issue) bool {
	if config.FilterLabels == "" || config.FilterLabels == "[]" {
		return true
	}
	var labels []string
	if err := json.Unmarshal([]byte(config.FilterLabels), &labels); err != nil || len(labels) == 0 {
		return true
	}
	present := make(map[string]struct{}, len(issue.Labels))
	for _, label := range issue.Labels {
		present[strings.ToLower(strings.TrimSpace(label.Name))] = struct{}{}
	}
	for _, label := range labels {
		if _, ok := present[strings.ToLower(strings.TrimSpace(label))]; ok {
			return true
		}
	}
	return false
}

// All rows in a page share a tracking snapshot. Reconcile each identity once,
// keeping the latest revision in its original position even if rows repeat.
func latestInPage[T any, K comparable](rows []T, identity func(T) (K, time.Time)) []T {
	positions := make(map[K]int, len(rows))
	unique := make([]T, 0, len(rows))
	for _, row := range rows {
		key, updated := identity(row)
		if pos, seen := positions[key]; seen {
			if _, previous := identity(unique[pos]); updated.After(previous) {
				unique[pos] = row
			}
			continue
		}
		positions[key] = len(unique)
		unique = append(unique, row)
	}
	return unique
}

// syncIssuePage takes the same locks as webhook deliveries before reading the
// page's mappings. Providers requiring inline HTTP calls keep per-issue locks.
func (s *IssueSyncService) syncIssuePage(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, owner, repo string, issues []Issue, skipComments bool, backfillSince *time.Time) []error {
	var tracked map[int]trackedSyncItem
	if !config.SyncComments || skipComments {
		numbers := make([]int, len(issues))
		for i := range issues {
			numbers[i] = issues[i].Number
		}
		unlock := s.lockIssues(config.ID, numbers)
		defer unlock()
		var err error
		tracked, err = s.trackedSyncItems(ctx, config.ID, numbers)
		if err != nil {
			return []error{err}
		}
	}

	var failures []error
	for i := range issues {
		if ctx.Err() != nil {
			break
		}
		issue := &issues[i]
		backfillPending := skipComments && backfillSince != nil && !issue.UpdatedAt.Before(*backfillSince)
		var err error
		if tracked == nil {
			err = s.syncIssue(ctx, provider, config, owner, repo, issue, false, false, backfillPending)
		} else {
			err = s.reconcileIssue(ctx, provider, config, owner, repo, issue, tracked[issue.Number], false, skipComments, backfillPending)
		}
		if err != nil {
			slog.Error("sync issue", "config_id", config.ID, "issue_number", issue.Number, "error", err)
			failures = append(failures, fmt.Errorf("issue #%d: %w", issue.Number, err))
		}
	}
	return failures
}

// syncIssue syncs a single remote issue to a Windshift item. force ignores the
// per-item updated_at equality check so webhook- and comment-driven runs still
// reconcile the issue's discussion. skipComments leaves the comment thread to a
// repository-level pass. backfillPending marks a mapping created without a full
// thread read, so a failed inline thread fetch can still be retried later.
func (s *IssueSyncService) syncIssue(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, owner, repo string, issue *Issue, force, skipComments, backfillPending bool) error {
	// Serialize per issue within this process so an overlapping poll and
	// webhook cannot both create the item. The mapping's unique constraint
	// remains the cross-process backstop.
	unlock := s.lockIssue(config.ID, issue.Number)
	defer unlock()

	tracked, err := s.trackedSyncItems(ctx, config.ID, []int{issue.Number})
	if err != nil {
		return err
	}
	return s.reconcileIssue(ctx, provider, config, owner, repo, issue, tracked[issue.Number], force, skipComments, backfillPending)
}

func (s *IssueSyncService) reconcileIssue(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, owner, repo string, issue *Issue, tracked trackedSyncItem, force, skipComments, backfillPending bool) error {
	syncItemID, itemID := tracked.syncItemID, tracked.itemID
	if syncItemID == 0 {
		if err := s.createItemFromIssueWithBackfill(ctx, config, issue, backfillPending); err != nil {
			return err
		}
		if config.SyncComments && !skipComments {
			var newSyncItemID, newItemID int
			if lookupErr := s.db.QueryRowContext(ctx,
				"SELECT id, item_id FROM issue_sync_items WHERE issue_sync_config_id = ? AND github_issue_number = ?",
				config.ID, issue.Number,
			).Scan(&newSyncItemID, &newItemID); lookupErr != nil {
				return fmt.Errorf("lookup created sync item: %w", lookupErr)
			}
			if syncErr := s.syncComments(ctx, provider, owner, repo, issue.Number, newSyncItemID, newItemID); syncErr != nil {
				return syncErr
			}
			return s.clearCommentBackfillPending(ctx, newSyncItemID)
		}
		return nil
	}
	belongs, err := s.itemBelongsToWorkspace(ctx, itemID, config.WorkspaceID)
	if err != nil {
		return err
	}
	if !belongs {
		return nil
	}
	lastGHUpdated := tracked.lastUpdated
	if tracked.syncLock {
		now := time.Now()
		if err := requireSyncWrite(s.db.ExecWriteContext(ctx,
			"UPDATE issue_sync_items SET sync_lock = ?, last_github_updated_at = ?, last_synced_at = ?, updated_at = ? WHERE id = ?",
			false, issue.UpdatedAt, now, now, syncItemID)); err != nil {
			return fmt.Errorf("clear issue sync lock: %w", err)
		}
	} else if !lastGHUpdated.Valid || issue.UpdatedAt.After(lastGHUpdated.Time) || (force && issue.UpdatedAt.Equal(lastGHUpdated.Time)) {
		if err := s.updateItemFromIssue(ctx, config, issue, itemID, syncItemID); err != nil {
			return err
		}
	}

	if config.SyncComments && !skipComments {
		if backfillPending {
			if err := requireSyncWrite(s.db.ExecWriteContext(ctx,
				"UPDATE issue_sync_items SET comment_backfill_pending = ?, updated_at = ? WHERE id = ?",
				true, time.Now(), syncItemID)); err != nil {
				return fmt.Errorf("mark pending comment thread: %w", err)
			}
		}
		if syncErr := s.syncComments(ctx, provider, owner, repo, issue.Number, syncItemID, itemID); syncErr != nil {
			return syncErr
		}
		return s.clearCommentBackfillPending(ctx, syncItemID)
	}

	return nil
}

// issueLockCount bounds the per-issue lock stripes.
const issueLockCount = 64

func (s *IssueSyncService) lockIssue(configID, issueNumber int) func() {
	index := (configID*31 + issueNumber) % issueLockCount
	if index < 0 {
		index = -index
	}
	s.issueLocks[index].Lock()
	return s.issueLocks[index].Unlock
}

// createItemFromIssueWithBackfill creates a new Windshift item from a remote
// issue. backfillPending records that the full comment thread still has to be
// read, so a failed thread fetch survives the run that created the mapping.
func (s *IssueSyncService) createItemFromIssueWithBackfill(ctx context.Context, config *models.IssueSyncConfig, issue *Issue, backfillPending bool) error {
	itemTypeID := resolveIssueItemType(config, issue)
	statusID, err := s.resolveIssueStatusID(config, itemTypeID, issue.State)
	if err != nil {
		return err
	}

	assigneeID := s.resolveAssigneeID(config, issue)

	milestoneID := s.resolveMilestoneID(config, issue)

	input := services.ItemCreateInput{
		WorkspaceID: config.WorkspaceID,
		ItemTypeID:  itemTypeID,
		Title:       issue.Title,
		Description: issue.Body,
		StatusID:    &statusID,
		PriorityID:  config.DefaultPriorityID,
		AssigneeID:  assigneeID,
	}

	milestoneIDs := []int{}
	if milestoneID != nil {
		milestoneIDs = append(milestoneIDs, *milestoneID)
	}
	input.MilestoneIDs = milestoneIDs
	item, err := services.NewExternalItemReconciliationService(s.db).Create(ctx, services.ExternalItemCreateRequest{
		Policy: services.GitHubIssueSyncReconciliationPolicy(),
		Input:  input,
		AfterCreate: func(ctx context.Context, tx database.Tx, itemID int) error {
			now := time.Now()
			if _, err := tx.ExecContext(ctx, `
			INSERT INTO issue_sync_items (
				issue_sync_config_id, item_id, github_issue_number, github_issue_id,
				github_issue_url, last_synced_at, last_github_updated_at, comment_backfill_pending,
				created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
				config.ID, itemID, issue.Number, issue.ID,
				issue.URL, now, issue.UpdatedAt, backfillPending, now, now,
			); err != nil {
				return fmt.Errorf("insert sync item: %w", err)
			}

			// Keep item, labels, and sync metadata atomic.
			if err := s.syncLabels(ctx, tx, config, issue, itemID); err != nil {
				return fmt.Errorf("sync labels: %w", err)
			}
			return nil
		},
	})
	if err != nil {
		return fmt.Errorf("create item from issue: %w", err)
	}

	slog.Info("created item from remote issue",
		"config_id", config.ID, "issue_number", issue.Number, "item_id", item.ID)

	return nil
}

// updateItemFromIssue updates an existing Windshift item from a changed remote issue.
func (s *IssueSyncService) updateItemFromIssue(ctx context.Context, config *models.IssueSyncConfig, issue *Issue, itemID, syncItemID int) error {
	var currentItemType sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT item_type_id FROM items WHERE id = ?", itemID).Scan(&currentItemType); err != nil {
		return fmt.Errorf("load item type: %w", err)
	}
	var itemTypeID *int
	if currentItemType.Valid {
		id := int(currentItemType.Int64)
		itemTypeID = &id
	}
	statusMapping, reverseMapping, found, err := s.syncMappingsForItemType(config, itemTypeID)
	if err != nil {
		return invalidSyncField("status_mapping", err.Error())
	}
	updateData := map[string]any{
		"title":       issue.Title,
		"description": issue.Body,
	}
	var mappedStatusID *int
	if found {
		if statusID := statusMapping[issue.State]; statusID > 0 && validIssueState(issue.State) {
			mappedStatusID = &statusID
			updateData["status_id"] = statusID
		} else if isDefaultIssueItemType(config, itemTypeID) {
			return invalidSyncField("status_mapping", "missing or invalid mapping for remote issue state")
		} else {
			found = false
		}
	}
	if !found {
		s.recordSyncWarning(config.ID, fmt.Sprintf("Skipped status update for item %d: no open/closed status mapping for its item type", itemID))
	}
	if hasMappingEntries(config.AssigneeMappings) {
		updateData["assignee_id"] = nil
		if assigneeID := s.resolveAssigneeID(config, issue); assigneeID != nil {
			updateData["assignee_id"] = *assigneeID
		}
	}
	if hasMappingEntries(config.MilestoneMappings) {
		milestoneIDs := []int{}
		if milestoneID := s.resolveMilestoneID(config, issue); milestoneID != nil {
			milestoneIDs = append(milestoneIDs, *milestoneID)
		}
		updateData["milestone_ids"] = milestoneIDs
	}
	updateReq := services.ExternalItemUpdateRequest{
		Policy:     services.GitHubIssueSyncReconciliationPolicy(),
		ItemID:     itemID,
		UpdateData: updateData,
		AfterUpdate: func(ctx context.Context, tx database.Tx, _, _ *models.Item) error {
			now := time.Now()
			result, err := tx.ExecContext(ctx,
				"UPDATE issue_sync_items SET last_synced_at = ?, last_github_updated_at = ?, updated_at = ? WHERE id = ?",
				now, issue.UpdatedAt, now, syncItemID)
			if err != nil {
				return fmt.Errorf("update sync item %d: %w", syncItemID, err)
			}
			rowsAffected, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("count updated sync items: %w", err)
			}
			if rowsAffected != 1 {
				return fmt.Errorf("sync item %d not found", syncItemID)
			}
			if err := s.syncLabels(ctx, tx, config, issue, itemID); err != nil {
				return fmt.Errorf("sync labels: %w", err)
			}
			return nil
		},
	}
	if mappedStatusID != nil {
		updateReq.KeepStatus = func(ctx context.Context, tx database.Tx, current *models.Item) (bool, error) {
			return s.statusRepresentsIssueState(ctx, tx, statusMapping, reverseMapping, current.StatusID, issue.State)
		}
	}
	_, err = services.NewExternalItemReconciliationService(s.db).Update(ctx, updateReq)
	if err != nil {
		return fmt.Errorf("update item from issue: %w", err)
	}

	slog.Info("updated item from remote issue",
		"config_id", config.ID, "issue_number", issue.Number, "item_id", itemID)

	return nil
}

// PushStatusToGitHub pushes a Windshift status change back to GitHub.
func (s *IssueSyncService) PushStatusToGitHub(ctx context.Context, itemID, newStatusID int) {
	var syncItemID int
	var configID int
	var issueNumber int
	var repoName string
	var connectionID int
	var workspaceID int
	var reverseMapping string
	var statusMapping string
	var itemTypeStatusMappings string
	var defaultItemTypeID sql.NullInt64
	var itemTypeID sql.NullInt64

	err := s.db.QueryRowContext(ctx, `
		SELECT isi.id, isi.issue_sync_config_id, isi.github_issue_number,
			   wr.repository_name, wr.workspace_scm_connection_id, wsc.workspace_id,
			   isc.status_mapping, isc.reverse_status_mapping,
			   isc.default_item_type_id, isc.item_type_status_mappings,
			   i.item_type_id
		FROM issue_sync_items isi
		JOIN issue_sync_configs isc ON isc.id = isi.issue_sync_config_id
		JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		JOIN items i ON i.id = isi.item_id AND i.workspace_id = wsc.workspace_id
		WHERE isi.item_id = ? AND isc.sync_enabled = ? AND `+repository.SCMWorkspaceEligibilitySQL+`
	`, itemID, true).Scan(&syncItemID, &configID, &issueNumber, &repoName, &connectionID, &workspaceID,
		&statusMapping, &reverseMapping, &defaultItemTypeID, &itemTypeStatusMappings, &itemTypeID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("lookup sync item for pushback", "item_id", itemID, "error", err)
		}
		return
	}

	config := &models.IssueSyncConfig{
		ID:                     configID,
		WorkspaceID:            workspaceID,
		StatusMapping:          statusMapping,
		ReverseStatusMapping:   reverseMapping,
		ItemTypeStatusMappings: itemTypeStatusMappings,
	}
	if defaultItemTypeID.Valid {
		id := int(defaultItemTypeID.Int64)
		config.DefaultItemTypeID = &id
	}
	var currentTypeID *int
	if itemTypeID.Valid {
		id := int(itemTypeID.Int64)
		currentTypeID = &id
	}
	_, statusMap, found, err := s.syncMappingsForItemType(config, currentTypeID)
	if err != nil || !found {
		if err != nil {
			slog.Error("resolve reverse status mapping", "config_id", configID, "error", err)
		}
		return
	}

	ghState, ok := statusMap[strconv.Itoa(newStatusID)]
	if !ok {
		return // No mapping for this status
	}

	// Resolve provider. Note: we deliberately do NOT set sync_lock yet — the lock
	// is the signal to the next inbound sync to skip one cycle (loopback
	// prevention), so we only set it if we actually issue the GitHub PATCH.
	// Setting it earlier and bailing on preflight would wedge the item.
	issueProvider, err := s.issueProvider(ctx, connectionID)
	if err != nil {
		slog.Error("resolve provider for status pushback", "config_id", configID, "error", err)
		return
	}

	parts := strings.SplitN(repoName, "/", 2)
	if len(parts) != 2 {
		return
	}

	if err := requireSyncWrite(s.db.ExecWriteContext(ctx,
		"UPDATE issue_sync_items SET sync_lock = ?, updated_at = ? WHERE id = ?",
		true, time.Now(), syncItemID)); err != nil {
		slog.Error("lock status push", "error", s.recordSyncError(configID, err))
		return
	}

	_, err = issueProvider.UpdateIssue(ctx, parts[0], parts[1], issueNumber, UpdateIssueOptions{
		State: &ghState,
	})
	if err != nil {
		slog.Error("push status to GitHub", "config_id", configID, "issue", issueNumber, "state", ghState, "error", err)
		if clearErr := requireSyncWrite(s.db.ExecWrite(
			"UPDATE issue_sync_items SET sync_lock = ?, updated_at = ? WHERE id = ?",
			false, time.Now(), syncItemID)); clearErr != nil {
			slog.Error("unlock status push", "error", s.recordSyncError(configID, errors.Join(err, clearErr)))
		}
	}
}

// syncComments pulls remote issue comments into Windshift. Every tracking write
// is checked and the first failure is returned so the caller's checkpoint stays
// behind retryable work; replays are idempotent because each comment is matched
// by its remote id and updated_at.
func (s *IssueSyncService) syncComments(ctx context.Context, provider IssueProvider, owner, repo string, issueNumber, syncItemID, itemID int) error {
	// Fetch remotely before opening the transaction.
	comments, err := provider.ListIssueComments(ctx, owner, repo, issueNumber)
	if err != nil {
		return fmt.Errorf("list issue comments for #%d: %w", issueNumber, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin comment sync tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	commentSvc := services.NewCommentService(s.db)
	batch := make([]syncComment, 0, len(comments))
	for _, comment := range comments {
		batch = append(batch, syncComment{syncItemID, itemID, comment})
	}
	changed, writeErrs := reconcileComments(ctx, tx, commentSvc, provider, batch)
	if len(writeErrs) > 0 {
		return fmt.Errorf("sync comments for #%d: %w", issueNumber, errors.Join(writeErrs...))
	}
	if changed[itemID] {
		if err := repository.NewItemRepository(s.db).TouchActivity(tx, itemID, time.Now()); err != nil {
			return fmt.Errorf("bump item activity for synced comments: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit comment sync tx: %w", err)
	}

	// Live-update publish (WI-483): provider-sourced comments committed; refresh
	// the item's comment list for anyone viewing it.
	if changed[itemID] {
		services.PublishItemChange(itemID)
	}
	return nil
}

type syncComment struct {
	syncItemID, itemID int
	remote             IssueComment
}

type commentKey struct {
	syncItemID int
	remoteID   int64
}

type trackedComment struct {
	id        int
	commentID sql.NullInt64
	updated   sql.NullTime
}

func trackedComments(ctx context.Context, tx database.Tx, batch []syncComment) (map[commentKey]trackedComment, error) {
	args := make([]any, 0, len(batch)*2)
	for _, c := range batch {
		args = append(args, c.syncItemID, c.remote.ID)
	}
	values := strings.TrimSuffix(strings.Repeat("(CAST(? AS INTEGER),CAST(? AS BIGINT)),", len(batch)), ",")
	rows, err := tx.QueryContext(ctx, `WITH requested(item, remote) AS (VALUES `+values+`)
		SELECT c.issue_sync_item_id, c.github_comment_id, c.id, c.comment_id, c.github_updated_at
		FROM issue_sync_comments c JOIN requested r ON c.issue_sync_item_id = r.item AND c.github_comment_id = r.remote`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	tracked := make(map[commentKey]trackedComment, len(batch))
	for rows.Next() {
		var key commentKey
		var c trackedComment
		if err := rows.Scan(&key.syncItemID, &key.remoteID, &c.id, &c.commentID, &c.updated); err != nil {
			return nil, err
		}
		tracked[key] = c
	}
	return tracked, rows.Err()
}

// reconcileComments uses the newest revision of each remote comment in a page.
// A targeted thread can exceed one page, so its lookups are chunked too.
func reconcileComments(ctx context.Context, tx database.Tx, commentSvc *services.CommentService, provider Provider, comments []syncComment) (map[int]bool, []error) {
	changed := make(map[int]bool)
	for batch := range slices.Chunk(comments, 100) {
		unique := latestInPage(batch, func(c syncComment) (commentKey, time.Time) {
			return commentKey{c.syncItemID, c.remote.ID}, c.remote.UpdatedAt
		})
		tracked, err := trackedComments(ctx, tx, unique)
		if err != nil {
			return nil, []error{fmt.Errorf("lookup synced comments: %w", err)}
		}
		if errs := writeSyncComments(ctx, tx, commentSvc, provider, unique, tracked, changed); len(errs) > 0 {
			return nil, errs
		}
	}
	return changed, nil
}

func writeSyncComments(ctx context.Context, tx database.Tx, commentSvc *services.CommentService, provider Provider, comments []syncComment, tracked map[commentKey]trackedComment, changed map[int]bool) []error {
	remoteName := providerDisplayName(provider)
	var writeErrs []error
	for _, c := range comments {
		syncItemID, itemID, remoteComment := c.syncItemID, c.itemID, c.remote
		if strings.Contains(remoteComment.Body, "commented in Windshift:") && strings.HasPrefix(remoteComment.Body, "**") {
			continue
		}

		link, exists := tracked[commentKey{syncItemID, remoteComment.ID}]
		if !exists {
			body := fmt.Sprintf("**@%s** commented on %s:\n\n%s", remoteComment.User.Username, remoteName, remoteComment.Body)
			now := time.Now()

			wsCommentID, insertErr := commentSvc.CreateInTx(ctx, tx, itemID, 0, body, now, itemevents.Integration(providerIntegrationRef(provider), "scm"))
			if insertErr != nil {
				writeErrs = append(writeErrs, fmt.Errorf("insert synced comment %d: %w", remoteComment.ID, insertErr))
				continue
			}

			if trackErr := requireSyncWrite(tx.ExecContext(ctx, `
				INSERT INTO issue_sync_comments (issue_sync_item_id, comment_id, github_comment_id, github_updated_at, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?)
			`, syncItemID, wsCommentID, remoteComment.ID, remoteComment.UpdatedAt, now, now)); trackErr != nil {
				writeErrs = append(writeErrs, fmt.Errorf("track synced comment %d: %w", remoteComment.ID, trackErr))
				continue
			}

			changed[itemID] = true
			continue
		}

		if !link.commentID.Valid {
			continue // Windshift comment was deleted, skip
		}
		if link.updated.Valid && !remoteComment.UpdatedAt.After(link.updated.Time) {
			continue // No changes
		}

		body := fmt.Sprintf("**@%s** commented on %s:\n\n%s", remoteComment.User.Username, remoteName, remoteComment.Body)
		now := time.Now()
		// Claim the newer timestamp before touching the body. The webhook thread
		// path and a repository page can both pass the freshness check above;
		// only the writer that owns the newest timestamp may change the text.
		result, claimErr := tx.ExecContext(ctx,
			`UPDATE issue_sync_comments SET github_updated_at = ?, updated_at = ?
			 WHERE id = ? AND (github_updated_at IS NULL OR github_updated_at < ?)
			 AND NOT EXISTS (SELECT 1 FROM issue_comment_outbox q WHERE q.comment_id = issue_sync_comments.comment_id)`,
			remoteComment.UpdatedAt, now, link.id, remoteComment.UpdatedAt)
		if claimErr != nil {
			writeErrs = append(writeErrs, fmt.Errorf("claim updated comment %d: %w", remoteComment.ID, claimErr))
			continue
		}
		claimed, claimRowsErr := result.RowsAffected()
		if claimRowsErr != nil {
			writeErrs = append(writeErrs, fmt.Errorf("count claimed comment %d: %w", remoteComment.ID, claimRowsErr))
			continue
		}
		if claimed == 0 {
			continue
		}
		if updateErr := commentSvc.UpdateContentInTx(ctx, tx, int(link.commentID.Int64), body, now); updateErr != nil {
			writeErrs = append(writeErrs, fmt.Errorf("update synced comment %d: %w", remoteComment.ID, updateErr))
			continue
		}
		changed[itemID] = true
	}
	return writeErrs
}

// backfillPendingIssueComments reads a bounded set of threads for mappings that
// still owes one. The marker is written when an incremental run creates the
// mapping and is cleared only after the thread commits, so a transient fetch
// failure is retried by the next scheduled run instead of being lost with the
// run that created the mapping.
func (s *IssueSyncService) backfillPendingIssueComments(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, owner, repo string, eligible map[int]bool) error {
	rows, err := s.db.QueryContext(ctx,
		`SELECT github_issue_number, id, item_id FROM issue_sync_items
		 WHERE issue_sync_config_id = ? AND comment_backfill_pending AND id > ? ORDER BY id LIMIT 10`,
		config.ID, config.Progress.AfterID)
	if err != nil {
		return fmt.Errorf("list pending comment backfills: %w", err)
	}
	type pendingBackfill struct {
		number     int
		syncItemID int
		itemID     int
	}
	var pending []pendingBackfill
	for rows.Next() {
		var row pendingBackfill
		if err := rows.Scan(&row.number, &row.syncItemID, &row.itemID); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan pending comment backfill: %w", err)
		}
		pending = append(pending, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate pending comment backfills: %w", err)
	}
	_ = rows.Close()

	for _, row := range pending {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("backfill interrupted: %w", err)
		}
		belongs, belongsErr := s.itemBelongsToWorkspace(ctx, row.itemID, config.WorkspaceID)
		if belongsErr != nil {
			return belongsErr
		}
		if !belongs {
			continue
		}
		issue, issueErr := provider.GetIssue(ctx, owner, repo, row.number)
		if errors.Is(issueErr, ErrNotFound) {
			if clearErr := s.clearCommentBackfillPending(ctx, row.syncItemID); clearErr != nil {
				return fmt.Errorf("issue #%d: %w", row.number, clearErr)
			}
			continue
		}
		if issueErr != nil {
			return fmt.Errorf("issue #%d: %w", row.number, issueErr)
		}
		matches := !issue.IsPullRequest && issueMatchesFilter(config, issue)
		if eligible != nil {
			eligible[row.number] = matches
		}
		if !matches {
			continue
		}
		unlock := s.lockIssue(config.ID, row.number)
		err := s.syncComments(ctx, provider, owner, repo, row.number, row.syncItemID, row.itemID)
		if err == nil {
			err = s.clearCommentBackfillPending(ctx, row.syncItemID)
		}
		unlock()
		if err != nil {
			return fmt.Errorf("backfill pending issue comments for #%d: %w", row.number, err)
		}
	}
	config.Progress.AfterID = 0
	if len(pending) == 10 {
		config.Progress.AfterID = pending[len(pending)-1].syncItemID
	}
	return nil
}

// clearCommentBackfillPending retires a satisfied full-thread backfill marker.
func (s *IssueSyncService) clearCommentBackfillPending(ctx context.Context, syncItemID int) error {
	if _, err := s.db.ExecWriteContext(ctx,
		"UPDATE issue_sync_items SET comment_backfill_pending = ?, updated_at = ? WHERE id = ? AND comment_backfill_pending = ?",
		false, time.Now(), syncItemID, true); err != nil {
		return fmt.Errorf("clear comment backfill pending: %w", err)
	}
	return nil
}

// syncRepoCommentPage writes one repository comment page in a single
// transaction. Issues the config does not track, or no longer matches its label
// filter, are read but never written.
func (s *IssueSyncService) syncRepoCommentPage(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, owner, repo string, rows []RepoComment, eligible map[int]bool) error {
	byIssue := make(map[int][]IssueComment, len(rows))
	numbers := make([]int, 0, len(rows))
	for _, row := range rows {
		if _, seen := byIssue[row.IssueNumber]; !seen {
			numbers = append(numbers, row.IssueNumber)
		}
		byIssue[row.IssueNumber] = append(byIssue[row.IssueNumber], row.Comment)
	}

	tracked, err := s.trackedSyncItems(ctx, config.ID, numbers)
	if err != nil {
		return err
	}

	// Resolve eligibility before opening the transaction so label checks can
	// issue provider requests without holding a database transaction.
	eligibleNumbers := make([]int, 0, len(numbers))
	for _, number := range numbers {
		if _, ok := tracked[number]; !ok {
			continue
		}
		ok, err := s.issueEligible(ctx, provider, config, owner, repo, number, eligible)
		if err != nil {
			return err
		}
		if ok {
			eligibleNumbers = append(eligibleNumbers, number)
		}
	}

	unlock := s.lockIssues(config.ID, eligibleNumbers)
	defer unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin repository comment tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	batch := make([]syncComment, 0, len(rows))
	for _, number := range eligibleNumbers {
		item := tracked[number]
		for _, comment := range byIssue[number] {
			batch = append(batch, syncComment{item.syncItemID, item.itemID, comment})
		}
	}
	changedItemIDs, writeErrs := reconcileComments(ctx, tx, services.NewCommentService(s.db), provider, batch)
	if len(writeErrs) > 0 {
		return fmt.Errorf("write repository comments: %w", errors.Join(writeErrs...))
	}

	now := time.Now()
	for itemID := range changedItemIDs {
		if err := repository.NewItemRepository(s.db).TouchActivity(tx, itemID, now); err != nil {
			return fmt.Errorf("bump item activity for synced comments: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit repository comment tx: %w", err)
	}
	for itemID := range changedItemIDs {
		services.PublishItemChange(itemID)
	}
	return nil
}

// issueEligible answers whether a tracked issue still matches the config's
// label filter. eligible is the run-scoped cache seeded from the issue pass;
// a nil cache means the config has no filter.
func (s *IssueSyncService) issueEligible(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, owner, repo string, number int, eligible map[int]bool) (bool, error) {
	if eligible == nil && (config.FilterLabels == "" || config.FilterLabels == "[]") {
		return true, nil
	}
	if ok, seen := eligible[number]; seen {
		return ok, nil
	}
	issue, err := provider.GetIssue(ctx, owner, repo, number)
	if errors.Is(err, ErrNotFound) {
		if eligible != nil {
			eligible[number] = false
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check issue #%d filter: %w", number, err)
	}
	ok := !issue.IsPullRequest && issueMatchesFilter(config, issue)
	if eligible != nil {
		eligible[number] = ok
	}
	return ok, nil
}

// lockIssues serializes page writes with the targeted webhook path for every
// issue on a page. Locks are taken in stripe order so concurrent pages cannot
// deadlock.
func (s *IssueSyncService) lockIssues(configID int, numbers []int) func() {
	indices := make([]int, 0, len(numbers))
	seen := make(map[int]struct{}, len(numbers))
	for _, number := range numbers {
		index := (configID*31 + number) % issueLockCount
		if index < 0 {
			index = -index
		}
		if _, ok := seen[index]; ok {
			continue
		}
		seen[index] = struct{}{}
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		s.issueLocks[index].Lock()
	}
	return func() {
		for i := len(indices) - 1; i >= 0; i-- {
			s.issueLocks[indices[i]].Unlock()
		}
	}
}

type trackedSyncItem struct {
	syncItemID  int
	itemID      int
	lastUpdated sql.NullTime
	syncLock    bool
}

// trackedSyncItems batch-resolves issue numbers to their synced items so a
// repository comment page needs one query instead of one per issue.
func (s *IssueSyncService) trackedSyncItems(ctx context.Context, configID int, numbers []int) (map[int]trackedSyncItem, error) {
	tracked := make(map[int]trackedSyncItem, len(numbers))
	if len(numbers) == 0 {
		return tracked, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(numbers)), ",")
	args := make([]any, 0, len(numbers)+1)
	args = append(args, configID)
	for _, number := range numbers {
		args = append(args, number)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT isi.github_issue_number, isi.id, isi.item_id, isi.last_github_updated_at, COALESCE(isi.sync_lock, FALSE)
		FROM issue_sync_items isi
		JOIN issue_sync_configs isc ON isc.id = isi.issue_sync_config_id
		JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		JOIN items i ON i.id = isi.item_id AND i.workspace_id = wsc.workspace_id
		WHERE isi.issue_sync_config_id = ? AND isi.github_issue_number IN (`+placeholders+`) AND `+repository.SCMWorkspaceEligibilitySQL+`
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("look up tracked issues: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var number int
		var item trackedSyncItem
		if err := rows.Scan(&number, &item.syncItemID, &item.itemID, &item.lastUpdated, &item.syncLock); err != nil {
			return nil, fmt.Errorf("scan tracked issue: %w", err)
		}
		tracked[number] = item
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tracked issues: %w", err)
	}
	return tracked, nil
}

// ProviderNamer is an optional provider extension for user-visible sync text.
type ProviderNamer interface {
	ProviderDisplayName() string
}

func providerDisplayName(provider Provider) string {
	if namer, ok := provider.(ProviderNamer); ok {
		if name := strings.TrimSpace(namer.ProviderDisplayName()); name != "" {
			return name
		}
	}
	return "the source repository"
}

// providerIntegrationRef is the lowercase actor reference recorded on events
// sourced from a forge.
func providerIntegrationRef(provider Provider) string {
	ref := strings.ToLower(strings.TrimSpace(providerDisplayName(provider)))
	ref = strings.ReplaceAll(ref, " ", "-")
	if ref == "" || ref == "the-source-repository" {
		return "scm"
	}
	return ref
}

// GetSyncConfigForWorkspace returns the sync config for a workspace, if any.
func (s *IssueSyncService) GetSyncConfigForWorkspace(ctx context.Context, workspaceID int) (*models.IssueSyncConfig, error) {
	var config models.IssueSyncConfig
	var progress string
	var lastSync sql.NullTime
	var lastError sql.NullString
	var lastWarning sql.NullString
	var defaultItemType, defaultPriority sql.NullInt64
	var createdBy sql.NullInt64

	err := s.db.QueryRowContext(ctx, `
		SELECT isc.id, isc.workspace_repository_id, isc.sync_enabled,
			   isc.status_mapping, isc.reverse_status_mapping,
			   isc.label_sync_mode, isc.label_mappings, isc.filter_labels,
			   isc.item_type_rules, isc.item_type_status_mappings,
			   isc.assignee_mappings, isc.milestone_mappings,
			   isc.default_item_type_id, isc.default_priority_id, isc.sync_comments,
			   isc.last_full_sync_at, isc.last_sync_error, isc.last_sync_warning, isc.sync_progress,
			   isc.created_by, isc.created_at, isc.updated_at,
			   wr.repository_name
		FROM issue_sync_configs isc
		JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		WHERE wsc.workspace_id = ? AND `+repository.SCMNonPersonalWorkspaceSQL+`
		LIMIT 1
	`, workspaceID).Scan(
		&config.ID, &config.WorkspaceRepositoryID, &config.SyncEnabled,
		&config.StatusMapping, &config.ReverseStatusMapping,
		&config.LabelSyncMode, &config.LabelMappings, &config.FilterLabels,
		&config.ItemTypeRules, &config.ItemTypeStatusMappings,
		&config.AssigneeMappings, &config.MilestoneMappings,
		&defaultItemType, &defaultPriority, &config.SyncComments,
		&lastSync, &lastError, &lastWarning, &progress,
		&createdBy, &config.CreatedAt, &config.UpdatedAt,
		&config.RepositoryName,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if lastSync.Valid {
		config.LastFullSyncAt = &lastSync.Time
	}
	if lastError.Valid {
		config.LastSyncError = lastError.String
	}
	if lastWarning.Valid {
		config.LastSyncWarning = lastWarning.String
	}
	if err := json.Unmarshal([]byte(progress), &config.Progress); err != nil {
		return nil, fmt.Errorf("read sync progress: %w", err)
	}
	if defaultItemType.Valid {
		v := int(defaultItemType.Int64)
		config.DefaultItemTypeID = &v
	}
	if defaultPriority.Valid {
		v := int(defaultPriority.Int64)
		config.DefaultPriorityID = &v
	}
	if createdBy.Valid {
		v := int(createdBy.Int64)
		config.CreatedBy = &v
	}
	config.WorkspaceID = workspaceID

	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM issue_sync_items isi JOIN items i ON i.id = isi.item_id
		WHERE isi.issue_sync_config_id = ? AND i.workspace_id = ?`, config.ID, workspaceID,
	).Scan(&config.SyncedItemCount); err != nil {
		return nil, fmt.Errorf("count synced items: %w", err)
	}

	return &config, nil
}

// itemBelongsToWorkspace reports whether the item still belongs to the
// workspace that owns an issue-sync config.
func (s *IssueSyncService) itemBelongsToWorkspace(ctx context.Context, itemID, workspaceID int) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM items WHERE id = ? AND workspace_id = ?)
	`, itemID, workspaceID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check issue sync item workspace: %w", err)
	}
	return ok, nil
}

// VerifyRepositoryInWorkspace returns true when the given workspace repository
// belongs to the given workspace.
func (s *IssueSyncService) VerifyRepositoryInWorkspace(ctx context.Context, workspaceRepositoryID, workspaceID int) (bool, error) {
	var repoWorkspaceID int
	err := s.db.QueryRowContext(ctx, `
		SELECT wsc.workspace_id FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		WHERE wr.id = ?
	`, workspaceRepositoryID).Scan(&repoWorkspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return repoWorkspaceID == workspaceID, nil
}

// CreateSyncConfig validates the draft before enabling any provider operations.
func (s *IssueSyncService) CreateSyncConfig(ctx context.Context, workspaceID, createdByUserID int, req models.IssueSyncConfigRequest) (*models.IssueSyncConfig, error) {
	req = syncConfigDefaults(req, &models.IssueSyncConfig{})
	var existingID int
	err := s.db.QueryRowContext(ctx, `
		SELECT isc.id
		FROM issue_sync_configs isc
		JOIN workspace_repositories wr_existing ON wr_existing.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc_existing ON wsc_existing.id = wr_existing.workspace_scm_connection_id
		WHERE wsc_existing.workspace_id = ?
		LIMIT 1
	`, workspaceID).Scan(&existingID)
	if err == nil {
		return nil, ErrSyncConfigExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("check existing sync config: %w", err)
	}
	capabilities, err := s.checkSyncSave(ctx, workspaceID, req)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecWriteContext(ctx, `
		INSERT INTO issue_sync_configs (
			workspace_repository_id, sync_enabled,
			status_mapping, reverse_status_mapping,
			label_sync_mode, label_mappings, filter_labels,
			item_type_rules, item_type_status_mappings,
			assignee_mappings, milestone_mappings,
			default_item_type_id, default_priority_id,
			sync_comments, created_by
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		req.WorkspaceRepositoryID, req.SyncEnabled,
		req.StatusMapping, req.ReverseStatusMapping,
		req.LabelSyncMode, req.LabelMappings, req.FilterLabels,
		req.ItemTypeRules, req.ItemTypeStatusMappings,
		req.AssigneeMappings, req.MilestoneMappings,
		req.DefaultItemTypeID, req.DefaultPriorityID,
		req.SyncComments, createdByUserID,
	)
	if err != nil {
		return nil, err
	}
	return s.savedConfig(ctx, workspaceID, capabilities)
}

// UpdateSyncConfig updates the writable fields on a sync config row.
func (s *IssueSyncService) UpdateSyncConfig(ctx context.Context, config *models.IssueSyncConfig, req models.IssueSyncConfigRequest) (*models.IssueSyncConfig, error) {
	req = syncConfigDefaults(req, config)
	if req.WorkspaceRepositoryID != config.WorkspaceRepositoryID {
		return nil, invalidSyncField("workspace_repository_id", "cannot change the repository of an existing sync")
	}
	capabilities, err := s.checkSyncSave(ctx, config.WorkspaceID, req)
	if err != nil {
		return nil, err
	}
	err = requireSyncWrite(s.db.ExecWriteContext(ctx, `
		UPDATE issue_sync_configs SET
			sync_progress = CASE WHEN filter_labels = ? AND sync_comments = ? THEN sync_progress ELSE '{}' END,
			last_full_sync_at = CASE WHEN filter_labels = ? THEN last_full_sync_at ELSE NULL END,
			sync_enabled = ?, status_mapping = ?, reverse_status_mapping = ?,
			label_sync_mode = ?, label_mappings = ?, filter_labels = ?,
			item_type_rules = ?, item_type_status_mappings = ?,
			assignee_mappings = ?, milestone_mappings = ?,
			default_item_type_id = ?, default_priority_id = ?,
			sync_comments = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND workspace_repository_id = ?
	`,
		req.FilterLabels, req.SyncComments, req.FilterLabels, req.SyncEnabled, req.StatusMapping, req.ReverseStatusMapping,
		req.LabelSyncMode, req.LabelMappings, req.FilterLabels,
		req.ItemTypeRules, req.ItemTypeStatusMappings,
		req.AssigneeMappings, req.MilestoneMappings,
		req.DefaultItemTypeID, req.DefaultPriorityID,
		req.SyncComments, config.ID, config.WorkspaceRepositoryID,
	))
	if err != nil {
		return nil, err
	}
	return s.savedConfig(ctx, config.WorkspaceID, capabilities)
}

func (s *IssueSyncService) savedConfig(ctx context.Context, workspaceID int, capabilities *models.IssueSyncCapabilities) (*models.IssueSyncConfig, error) {
	cfg, err := s.GetSyncConfigForWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, sql.ErrNoRows
	}
	cfg.Capabilities = capabilities
	return cfg, nil
}

// DeleteSyncConfig removes a sync config row. Cascades clean up linked
// issue_sync_items rows.
func (s *IssueSyncService) DeleteSyncConfig(ctx context.Context, configID int) error {
	_, err := s.db.ExecWriteContext(ctx, "DELETE FROM issue_sync_configs WHERE id = ?", configID)
	return err
}

const MaxSyncedItemsPageSize = 100

// GetSyncedItems returns one page of links in repository issue-number order.
func (s *IssueSyncService) GetSyncedItems(ctx context.Context, config *models.IssueSyncConfig, limit, offset int) ([]models.IssueSyncItem, error) {
	if limit < 1 || limit > MaxSyncedItemsPageSize || offset < 0 {
		return nil, errors.New("invalid synced items page")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT isi.id, isi.issue_sync_config_id, isi.item_id,
			   isi.github_issue_number, isi.github_issue_id, isi.github_issue_url,
			   isi.last_synced_at, isi.last_github_updated_at, isi.sync_lock,
			   isi.created_at, isi.updated_at, i.title, i.workspace_item_number, w.key
		FROM issue_sync_items isi
		JOIN items i ON i.id = isi.item_id
		JOIN workspaces w ON w.id = i.workspace_id
		WHERE isi.issue_sync_config_id = ? AND i.workspace_id = ?
		ORDER BY isi.github_issue_number
		LIMIT ? OFFSET ?
	`, config.ID, config.WorkspaceID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]models.IssueSyncItem, 0, limit)
	for rows.Next() {
		var item models.IssueSyncItem
		var lastSync, lastGH sql.NullTime
		if err := rows.Scan(
			&item.ID, &item.IssueSyncConfigID, &item.ItemID,
			&item.GitHubIssueNumber, &item.GitHubIssueID, &item.GitHubIssueURL,
			&lastSync, &lastGH, &item.SyncLock,
			&item.CreatedAt, &item.UpdatedAt, &item.ItemTitle, &item.WorkspaceItemNumber, &item.WorkspaceKey,
		); err != nil {
			return nil, err
		}
		if lastSync.Valid {
			item.LastSyncedAt = &lastSync.Time
		}
		if lastGH.Valid {
			item.LastGitHubUpdatedAt = &lastGH.Time
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// TriggerSync runs a single sync for a specific config.
func (s *IssueSyncService) TriggerSync(ctx context.Context, configID int) error {
	return s.runSyncJobs(ctx, []int{configID}, initialSync)
}

// TriggerManualSync checks the live connection within the same lock as the import.
func (s *IssueSyncService) TriggerManualSync(ctx context.Context, configID int) error {
	return s.runSyncJobs(ctx, []int{configID}, manualSync)
}

func (s *IssueSyncService) loadSyncJob(ctx context.Context, configID int, source syncSource) (*syncJob, error) {
	scheduled := source == scheduledSync
	var target issueSyncTarget
	var progress string
	var config models.IssueSyncConfig
	var lastSync sql.NullTime
	var lastWarning sql.NullString
	var defaultItemType, defaultPriority sql.NullInt64

	err := s.db.QueryRowContext(ctx, `
		SELECT isc.id, isc.workspace_repository_id, isc.status_mapping, isc.reverse_status_mapping,
			   isc.label_sync_mode, isc.label_mappings, isc.filter_labels,
			   isc.item_type_rules, isc.item_type_status_mappings,
			   isc.assignee_mappings, isc.milestone_mappings,
			   isc.default_item_type_id, isc.default_priority_id, isc.sync_comments,
			   isc.last_full_sync_at, isc.last_sync_warning, isc.sync_progress,
			   wr.repository_name, wr.repository_external_id, wr.workspace_scm_connection_id,
			   wsc.workspace_id
		FROM issue_sync_configs isc
		JOIN workspace_repositories wr ON wr.id = isc.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE isc.id = ? AND `+repository.SCMWorkspaceEligibilitySQL+`
		  AND (NOT ? OR (isc.sync_enabled AND wr.is_active AND wsc.enabled))
	`, configID, scheduled).Scan(
		&config.ID, &config.WorkspaceRepositoryID,
		&config.StatusMapping, &config.ReverseStatusMapping,
		&config.LabelSyncMode, &config.LabelMappings, &config.FilterLabels,
		&config.ItemTypeRules, &config.ItemTypeStatusMappings,
		&config.AssigneeMappings, &config.MilestoneMappings,
		&defaultItemType, &defaultPriority, &config.SyncComments,
		&lastSync, &lastWarning, &progress,
		&target.name, &target.externalID, &target.connectionID, &config.WorkspaceID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %w", ErrSyncTargetUnavailable, err)
	}
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	if lastSync.Valid {
		config.LastFullSyncAt = &lastSync.Time
	}
	if lastWarning.Valid {
		config.LastSyncWarning = lastWarning.String
	}
	if defaultItemType.Valid {
		v := int(defaultItemType.Int64)
		config.DefaultItemTypeID = &v
	}
	if defaultPriority.Valid {
		v := int(defaultPriority.Int64)
		config.DefaultPriorityID = &v
	}

	if err := json.Unmarshal([]byte(progress), &config.Progress); err != nil {
		return nil, fmt.Errorf("read sync progress: %w", err)
	}
	if retry := config.Progress.RetryAt; retry != nil && time.Now().Before(*retry) && (scheduled || !config.Progress.Denied) {
		return nil, fmt.Errorf("%w until %s", ErrRateLimited, retry.Format(time.RFC3339))
	}
	if err := s.validateSyncRun(ctx, &config); err != nil {
		return nil, s.recordSyncError(config.ID, err)
	}
	provider, err := s.issueProvider(ctx, target.connectionID)
	if err != nil {
		return nil, s.recordSyncError(config.ID, err)
	}
	if source == manualSync {
		if _, err = s.probeSyncAccess(ctx, provider, target, config.ReverseStatusMapping, config.SyncComments); err != nil {
			return nil, err
		}
	}
	return newSyncJob(s, provider, &config, target.name, scheduled)
}

func (s *IssueSyncService) issueProvider(ctx context.Context, connectionID int) (IssueProvider, error) {
	resolver := NewCredentialResolver(s.db, s.encryption, s.httpClients).EnabledConnectionsOnly()
	creds, err := resolver.GetCredentialsByConnectionID(ctx, connectionID)
	if err != nil {
		return nil, invalidSyncField("connection", "configure a workspace token, check the provider token or reconnect the workspace account in Source Control")
	}
	if creds.ProviderType != models.SCMProviderTypeGitHub && creds.ProviderType != models.SCMProviderTypeGitea {
		return nil, unsupportedIssueSync()
	}
	switch creds.AuthMethod {
	case models.SCMAuthMethodGitHubApp:
		if creds.ProviderType != models.SCMProviderTypeGitHub || creds.GitHubAppID == "" || creds.GitHubAppPrivateKey == "" || creds.GitHubAppInstallationID == "" || creds.GitHubAppInstallationID == "0" {
			return nil, invalidSyncField("connection", "complete the GitHub App installation in Source Control")
		}
	case models.SCMAuthMethodPAT, models.SCMAuthMethodOAuth:
		if creds.PersonalAccessToken == "" && creds.OAuthAccessToken == "" {
			return nil, invalidSyncField("connection", "connect a workspace account or configure a workspace or provider token in Source Control")
		}
	default:
		return nil, invalidSyncField("connection", "choose a personal access token, OAuth account or GitHub App installation")
	}
	provider, err := resolver.CreateProvider(creds)
	if err != nil {
		return nil, invalidSyncField("connection", "check the provider URL and credentials in Source Control")
	}
	issues, ok := provider.(IssueProvider)
	if !ok {
		return nil, errors.New("provider does not support issue sync")
	}
	return issues, nil
}

// Helper methods

// statusRepresentsIssueState reports whether an item status already stands for
// the remote state. Remote issues only know open and closed, so a status such as
// "In Progress" must survive edits that leave the state alone. The forward
// mapping decides first, then the reverse mapping, then whether the status
// belongs to a completed category.
func (s *IssueSyncService) statusRepresentsIssueState(ctx context.Context, tx database.Tx, mapping map[string]int, reverse map[string]string, statusID *int, ghState string) (bool, error) {
	if statusID == nil {
		return false, nil
	}
	if *statusID == mapping["open"] || *statusID == mapping["closed"] {
		return *statusID == mapping[ghState], nil
	}
	if state := reverse[strconv.Itoa(*statusID)]; validIssueState(state) {
		return state == ghState, nil
	}
	completed, err := repository.NewStatusRepository(s.db).IsCompletedInTx(ctx, tx, *statusID)
	if err != nil {
		return false, err
	}
	return completed == (ghState == "closed"), nil
}

func hasMappingEntries(raw string) bool {
	var mapping map[string]int
	return json.Unmarshal([]byte(raw), &mapping) == nil && len(mapping) > 0
}

func (s *IssueSyncService) resolveAssigneeID(config *models.IssueSyncConfig, issue *Issue) *int {
	if len(issue.Assignees) == 0 {
		return nil
	}
	var mapping map[string]int
	if err := json.Unmarshal([]byte(config.AssigneeMappings), &mapping); err != nil {
		return nil
	}
	// Use first matching assignee
	for _, a := range issue.Assignees {
		if id, ok := mapping[a.Username]; ok {
			return &id
		}
	}
	return nil
}

func (s *IssueSyncService) resolveMilestoneID(config *models.IssueSyncConfig, issue *Issue) *int {
	if issue.Milestone == nil {
		return nil
	}
	var mapping map[string]int
	if err := json.Unmarshal([]byte(config.MilestoneMappings), &mapping); err != nil {
		return nil
	}
	key := strconv.Itoa(issue.Milestone.Number)
	if id, ok := mapping[key]; ok {
		return &id
	}
	return nil
}

func (s *IssueSyncService) syncLabels(ctx context.Context, tx database.Tx, config *models.IssueSyncConfig, issue *Issue, itemID int) error {
	switch config.LabelSyncMode {
	case "", models.IssueSyncLabelNone:
		return nil
	case models.IssueSyncLabelMapped:
		var mappings []models.LabelMapping
		if err := json.Unmarshal([]byte(config.LabelMappings), &mappings); err != nil {
			return fmt.Errorf("parse label mappings: %w", err)
		}
		if len(mappings) == 0 {
			return nil
		}

		ghToWS := make(map[string]int, len(mappings))
		managed := make(map[int]bool, len(mappings))
		for _, m := range mappings {
			ghToWS[strings.ToLower(strings.TrimSpace(m.GitHubLabel))] = m.WindshiftLabelID
			managed[m.WindshiftLabelID] = true
		}

		labelRepo := repository.NewLabelRepository(s.db)
		existing, err := labelRepo.ListForItemTx(tx, itemID)
		if err != nil {
			return fmt.Errorf("list labels for mapped sync: %w", err)
		}
		labelIDs := make([]int, 0, len(existing)+len(issue.Labels))
		for _, label := range existing {
			if !managed[label.ID] {
				labelIDs = append(labelIDs, label.ID)
			}
		}
		for _, l := range issue.Labels {
			if wsLabelID, ok := ghToWS[strings.ToLower(strings.TrimSpace(l.Name))]; ok {
				labelIDs = append(labelIDs, wsLabelID)
			}
		}
		if err := labelRepo.ReplaceItemLabelsTx(ctx, tx, itemID, labelIDs); err != nil {
			return fmt.Errorf("replace mapped labels: %w", err)
		}
	case models.IssueSyncLabelMirror:
		labelRepo := repository.NewLabelRepository(s.db)
		labelIDs := make([]int, 0, len(issue.Labels))
		for _, l := range issue.Labels {
			color := l.Color
			if color == "" {
				color = "808080"
			}
			labelID, err := labelRepo.EnsureByNameTx(ctx, tx, l.Name, color)
			if err != nil {
				return fmt.Errorf("ensure mirrored label %q: %w", l.Name, err)
			}
			labelIDs = append(labelIDs, labelID)
		}
		if err := labelRepo.ReplaceItemLabelsTx(ctx, tx, itemID, labelIDs); err != nil {
			return fmt.Errorf("replace mirrored labels: %w", err)
		}
	default:
		return fmt.Errorf("unsupported label sync mode %q", config.LabelSyncMode)
	}
	return nil
}

func requireSyncWrite(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("expected one sync row, affected %d", n)
	}
	return nil
}

func (s *IssueSyncService) recordSyncError(configID int, cause error) error {
	err := requireSyncWrite(s.db.ExecWrite(
		"UPDATE issue_sync_configs SET last_sync_error = ?, updated_at = ? WHERE id = ?",
		cause.Error(), time.Now(), configID))
	if err != nil {
		return errors.Join(cause, fmt.Errorf("save sync error: %w", err))
	}
	return cause
}

// GetGitHubLabels fetches labels from a GitHub repository for mapping UI.
// workspaceID gates the lookup: the repo must belong to that workspace, otherwise
// ErrRepositoryNotInWorkspace is returned (handlers map this to 404).
func (s *IssueSyncService) GetGitHubLabels(ctx context.Context, workspaceID, workspaceRepoID int) ([]IssueLabel, error) {
	belongs, err := s.VerifyRepositoryInWorkspace(ctx, workspaceRepoID, workspaceID)
	if err != nil {
		return nil, err
	}
	if !belongs {
		return nil, ErrRepositoryNotInWorkspace
	}

	provider, repoName, err := s.resolveProviderForRepo(ctx, workspaceRepoID)
	if err != nil {
		return nil, err
	}

	issueProvider, ok := provider.(IssueProvider)
	if !ok {
		return nil, fmt.Errorf("provider does not support issues")
	}

	parts := strings.SplitN(repoName, "/", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid repository name: %s", repoName)
	}

	return issueProvider.ListRepoLabels(ctx, parts[0], parts[1])
}

// GetGitHubMilestones fetches milestones from a GitHub repository for mapping UI.
// See GetGitHubLabels for the workspaceID gating contract.
func (s *IssueSyncService) GetGitHubMilestones(ctx context.Context, workspaceID, workspaceRepoID int) ([]IssueMilestone, error) {
	belongs, err := s.VerifyRepositoryInWorkspace(ctx, workspaceRepoID, workspaceID)
	if err != nil {
		return nil, err
	}
	if !belongs {
		return nil, ErrRepositoryNotInWorkspace
	}

	provider, repoName, err := s.resolveProviderForRepo(ctx, workspaceRepoID)
	if err != nil {
		return nil, err
	}

	issueProvider, ok := provider.(IssueProvider)
	if !ok {
		return nil, fmt.Errorf("provider does not support issues")
	}

	parts := strings.SplitN(repoName, "/", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid repository name: %s", repoName)
	}

	return issueProvider.ListRepoMilestones(ctx, parts[0], parts[1])
}

func (s *IssueSyncService) resolveProviderForRepo(ctx context.Context, workspaceRepoID int) (Provider, string, error) {
	var repoName string
	var connectionID int

	err := s.db.QueryRowContext(ctx, `
		SELECT wr.repository_name, wr.workspace_scm_connection_id
		FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE wr.id = ? AND `+repository.SCMWorkspaceEligibilitySQL+`
	`, workspaceRepoID).Scan(&repoName, &connectionID)
	if err != nil {
		return nil, "", fmt.Errorf("lookup repo: %w", err)
	}

	provider, err := s.issueProvider(ctx, connectionID)
	if err != nil {
		return nil, "", err
	}

	return provider, repoName, nil
}
