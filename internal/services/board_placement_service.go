package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"windshift/internal/database"
	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sanitize"
)

func (s *CollectionApplicationService) requirePortalManager(ctx context.Context, userID, channelID int) error {
	repo := repository.NewChannelRepository(s.db)
	channel, err := repo.FindByID(ctx, channelID)
	if errors.Is(err, repository.ErrNotFound) {
		return ErrCollectionNotFound
	}
	if err != nil {
		return err
	}
	if channel.Type != "portal" {
		return collectionValidation("board placements require a portal channel")
	}
	admin, err := s.permissions.IsSystemAdmin(userID)
	if err != nil {
		return err
	}
	if admin {
		return nil
	}
	allowed, err := repo.UserCanManage(ctx, userID, channelID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrCollectionForbidden
	}
	return nil
}

// requireEligibleBoardPlacementSource applies the same authority and board
// state as creating the link, so discovery never reveals a board the actor
// could not add.
func (s *CollectionApplicationService) requireEligibleBoardPlacementSource(ctx context.Context, userID, channelID, collectionID int) error {
	enabled, err := s.boardsEnabled()
	if err != nil {
		return err
	}
	if !enabled {
		return NewServiceError(http.StatusConflict, "board sharing is paused on this instance")
	}
	admin, err := s.permissions.IsSystemAdmin(userID)
	if err != nil {
		return err
	}
	collection, err := s.repository.GetModel(collectionID)
	if errors.Is(err, repository.ErrNotFound) {
		return ErrCollectionNotFound
	}
	if err != nil {
		return err
	}
	if !admin && (collection.CreatedBy == nil || *collection.CreatedBy != userID) {
		return ErrCollectionForbidden
	}
	if err := s.validatePublicPermission(userID, true); err != nil {
		return err
	}
	var eligibleID int
	from := boardPlacementEligibilityFrom(admin)
	args := []any{channelID}
	if !admin {
		args = append(args, userID)
	}
	args = append(args, collectionID)
	err = s.db.QueryRowContext(ctx, `SELECT c.id`+from+` AND c.id = ?`, args...).Scan(&eligibleID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	switch {
	case collection.IsPrivate:
		return NewServiceError(http.StatusConflict, "this board is private; make the collection shared before adding it to a portal")
	case collection.PublicRevokedAt != nil:
		return NewServiceError(http.StatusConflict, "an administrator must allow re-publishing this board")
	case !collection.BoardEnabled:
		return NewServiceError(http.StatusConflict, "enable board sharing for this collection before adding it to a portal")
	default:
		return NewServiceError(http.StatusConflict, "this board is already linked to this portal")
	}
}

// boardPlacementEligibilityFrom is the single eligibility predicate shared by
// discovery and creation. Callers authorize the portal manager separately and
// bind the channel, optional owner, and trailing collection or search values.
func boardPlacementEligibilityFrom(admin bool) string {
	query := ` FROM collections c
		LEFT JOIN users u ON u.id = c.created_by
		LEFT JOIN workspaces w ON w.id = c.workspace_id
		WHERE c.is_private = false AND c.board_enabled = true AND c.public_revoked_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM board_placements p WHERE p.channel_id = ? AND p.collection_id = c.id)`
	if !admin {
		query += ` AND c.created_by = ?`
	}
	return query
}

func boardPlacementUnavailableReason(board BoardSharing, instanceEnabled bool) string {
	switch {
	case !instanceEnabled:
		return "Board sharing is paused on this instance."
	case board.IsPrivate:
		return "This collection is private."
	case board.RevokedAt != nil:
		return "This board publication was revoked."
	case !board.Enabled:
		return "Board sharing is disabled for this collection."
	default:
		return ""
	}
}

type BoardPlacementCandidate struct {
	CollectionID  int    `json:"collection_id"`
	Name          string `json:"name"`
	WorkspaceName string `json:"workspace_name"`
	OwnerName     string `json:"owner_name"`
}

type BoardPlacementCandidatePage struct {
	Items           []BoardPlacementCandidate
	Total           int
	InstanceEnabled bool
}

// ListBoardPlacementCandidates returns boards the actor may add to this portal.
// It shares the save-time eligibility predicate, so the picker cannot offer a
// board that would be rejected on save. Name and slug matching happens in the
// database with Unicode-aware folding so counts and pages stay exact.
func (s *CollectionApplicationService) ListBoardPlacementCandidates(ctx context.Context, userID, channelID int, query string, limit, offset int) (BoardPlacementCandidatePage, error) {
	page := BoardPlacementCandidatePage{Items: []BoardPlacementCandidate{}}
	if err := s.requirePortalManager(ctx, userID, channelID); err != nil {
		return page, err
	}
	enabled, err := s.boardsEnabled()
	if err != nil {
		return page, err
	}
	page.InstanceEnabled = enabled
	if !enabled {
		return page, nil
	}
	admin, err := s.permissions.IsSystemAdmin(userID)
	if err != nil {
		return page, err
	}
	if !admin {
		if err := s.validatePublicPermission(userID, true); err != nil {
			if errors.Is(err, ErrCollectionForbidden) {
				return page, nil
			}
			return page, err
		}
	}
	from := boardPlacementEligibilityFrom(admin)
	args := []any{channelID}
	if !admin {
		args = append(args, userID)
	}
	search := ""
	if q := strings.TrimSpace(query); q != "" {
		pattern := "%" + escapeBoardSearch(database.FoldSearchText(q)) + "%"
		search = ` AND (c.search_name LIKE ? ESCAPE '!' OR COALESCE(c.public_slug, '') LIKE ? ESCAPE '!')`
		args = append(args, pattern, pattern)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+from+search, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	selectCandidates := `SELECT c.id, c.name, COALESCE(w.name, ''), COALESCE(NULLIF(TRIM(u.first_name || ' ' || u.last_name), ''), u.username, '')` + from + search
	queryArgs := make([]any, 0, len(args)+2)
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, max(1, limit), max(0, offset))
	rows, err := s.db.QueryContext(ctx, selectCandidates+` ORDER BY c.search_name, c.id LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item BoardPlacementCandidate
		if err := rows.Scan(&item.CollectionID, &item.Name, &item.WorkspaceName, &item.OwnerName); err != nil {
			return page, err
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

// escapeBoardSearch keeps literal wildcard characters out of a LIKE pattern.
func escapeBoardSearch(value string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(value)
}

func (s *CollectionApplicationService) ListBoardPlacements(ctx context.Context, userID, channelID int) ([]models.BoardPlacement, error) {
	if err := s.requirePortalManager(ctx, userID, channelID); err != nil {
		return nil, err
	}
	items, err := repository.NewBoardPlacementRepository(s.db).List(ctx, channelID)
	if err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.CollectionID)
	}
	enabled, err := s.boardsEnabled()
	if err != nil {
		return nil, err
	}
	boards, err := s.boardSharingRows(ids, false, enabled)
	if err != nil {
		return nil, err
	}
	policy, err := repository.NewCustomerAccessRepository(s.db).Policy(ctx, "portal", channelID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		for _, board := range boards {
			if board.CollectionID != items[i].CollectionID {
				continue
			}
			baseline := board.Policy
			effective := intersectBoardPolicies(baseline, policy, items[i].Policy)
			items[i].SourceName, items[i].BaselinePolicy, items[i].EffectivePolicy, items[i].StandaloneEnabled = board.Name, &baseline, &effective, board.StandaloneEnabled
			items[i].WorkspaceName, items[i].OwnerName = board.WorkspaceName, board.OwnerName
			items[i].UnavailableReason = boardPlacementUnavailableReason(board, enabled)
			break
		}
	}
	return items, nil
}

func (s *CollectionApplicationService) SaveBoardPlacement(ctx context.Context, actor AuditActor, channelID int, id string, input models.BoardPlacement) (*models.BoardPlacement, error) {
	// Management summaries are read-only projections, not caller-controlled publication fields.
	input.SourceName, input.WorkspaceName, input.OwnerName, input.UnavailableReason = "", "", "", ""
	input.BaselinePolicy, input.EffectivePolicy, input.StandaloneEnabled = nil, nil, false
	if err := s.requirePortalManager(ctx, actor.UserID, channelID); err != nil {
		return nil, err
	}
	input.Label = sanitize.PlainTextField.Sanitize(strings.TrimSpace(input.Label))
	if input.Label == "" || len(input.Label) > 200 {
		return nil, collectionValidation("placement label must be 1-200 characters")
	}
	policy, err := repository.NewCustomerAccessRepository(s.db).ValidatePolicy(ctx, input.Policy)
	if err != nil {
		return nil, collectionValidation(err.Error())
	}
	input.Policy = policy
	repo := repository.NewBoardPlacementRepository(s.db)
	var before *models.BoardPlacement
	if id == "" {
		if input.Revision != 0 {
			return nil, collectionValidation("new placements must omit revision")
		}
		if err := s.requireEligibleBoardPlacementSource(ctx, actor.UserID, channelID, input.CollectionID); err != nil {
			return nil, err
		}
		id = uuid.NewString()
	} else {
		before, err = repo.Get(ctx, channelID, id)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrCollectionNotFound
		}
		if err != nil {
			return nil, err
		}
		if before.CollectionID != input.CollectionID {
			return nil, collectionValidation("a placement cannot change its publication")
		}
		if before.Revision != input.Revision {
			return nil, ErrCollectionConflict
		}
		_, _, boardErr := s.sharingCollection(actor.UserID, input.CollectionID)
		if boardErr != nil && !errors.Is(boardErr, ErrCollectionForbidden) {
			return nil, boardErr
		}
		if boardErr != nil && !policyNarrows(before.Policy, policy) {
			return nil, ErrCollectionForbidden
		}
	}
	input.ID, input.ChannelID, input.Revision = id, channelID, input.Revision+1
	raw, err := json.Marshal(policy.OrganisationIDs)
	if err != nil {
		return nil, err
	}
	err = database.WithTx(s.db, func(tx database.Tx) error {
		if before == nil {
			_, err = tx.Exec(`INSERT INTO board_placements (id, collection_id, channel_id, label, display_order, enabled, access_mode, organisation_ids, revision) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, input.CollectionID, channelID, input.Label, input.DisplayOrder, input.Enabled, policy.Mode, string(raw), input.Revision)
		} else {
			result, writeErr := tx.Exec(`UPDATE board_placements SET label = ?, display_order = ?, enabled = ?, access_mode = ?, organisation_ids = ?, revision = revision + 1 WHERE id = ? AND channel_id = ? AND revision = ?`,
				input.Label, input.DisplayOrder, input.Enabled, policy.Mode, string(raw), id, channelID, before.Revision)
			if writeErr != nil {
				return writeErr
			}
			count, writeErr := result.RowsAffected()
			if writeErr != nil {
				return writeErr
			}
			if count != 1 {
				return ErrCollectionConflict
			}
		}
		if err != nil {
			return err
		}
		return logger.LogAuditTx(ctx, tx, logger.AuditEvent{UserID: actor.UserID, Username: actor.Username, IPAddress: actor.IPAddress, UserAgent: actor.UserAgent,
			Source: actor.Source, ActionType: logger.ActionCollectionPlacementUpdate, ResourceType: logger.ResourceCollection, ResourceID: &input.CollectionID, Success: true,
			Details: map[string]any{"before": before, "after": input, "portal_id": channelID, "placement_id": id}})
	})
	if database.IsUniqueConstraintError(err) {
		return nil, NewServiceError(http.StatusConflict, "this board is already linked to this portal")
	}
	if err != nil {
		return nil, err
	}
	return &input, nil
}

func policyNarrows(before, after models.CustomerAccessPolicy) bool {
	if before.Mode == "public" {
		return true
	}
	if after.Mode != "organisations" {
		return false
	}
	return !slices.ContainsFunc(after.OrganisationIDs, func(id int) bool { return !slices.Contains(before.OrganisationIDs, id) })
}

func (s *CollectionApplicationService) DeleteBoardPlacement(ctx context.Context, actor AuditActor, channelID int, id string, revision int) error {
	if err := s.requirePortalManager(ctx, actor.UserID, channelID); err != nil {
		return err
	}
	before, err := repository.NewBoardPlacementRepository(s.db).Get(ctx, channelID, id)
	if errors.Is(err, repository.ErrNotFound) {
		return ErrCollectionNotFound
	}
	if err != nil {
		return err
	}
	return database.WithTx(s.db, func(tx database.Tx) error {
		result, err := tx.Exec(`DELETE FROM board_placements WHERE id = ? AND channel_id = ? AND revision = ?`, id, channelID, revision)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrCollectionConflict
		}
		return logger.LogAuditTx(ctx, tx, logger.AuditEvent{UserID: actor.UserID, Username: actor.Username, IPAddress: actor.IPAddress, UserAgent: actor.UserAgent,
			Source: actor.Source, ActionType: logger.ActionCollectionPlacementRemove, ResourceType: logger.ResourceCollection, ResourceID: &before.CollectionID, Success: true,
			Details: map[string]any{"before": before, "portal_id": channelID, "placement_id": id}})
	})
}
