package scm

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"windshift/internal/database"
	"windshift/internal/repository"
)

// StageComment commits delivery intent with the local mutation. Edits can
// supersede a pending create, but never export an unmirrored historical comment.
func (s *IssueSyncService) StageComment(tx database.Tx, itemID, commentID int, create bool) (int, error) {
	var mappingID, configID int
	err := tx.QueryRow(`
		SELECT m.id, cfg.id FROM issue_sync_items m
		JOIN issue_sync_configs cfg ON cfg.id = m.issue_sync_config_id
		JOIN workspace_repositories r ON r.id = cfg.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = r.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		JOIN items i ON i.id = m.item_id AND i.workspace_id = wsc.workspace_id
		WHERE m.item_id = ? AND cfg.sync_enabled AND cfg.sync_comments AND r.is_active
		AND wsc.enabled AND `+repository.SCMWorkspaceEligibilitySQL+`
		AND (? OR EXISTS (SELECT 1 FROM issue_sync_comments WHERE issue_sync_item_id = m.id AND comment_id = ?)
		       OR EXISTS (SELECT 1 FROM issue_comment_outbox WHERE issue_sync_item_id = m.id AND comment_id = ?))
		ORDER BY m.id LIMIT 1`, itemID, create, commentID, commentID).Scan(&mappingID, &configID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("lookup issue mapping: %w", err)
	}
	err = requireSyncWrite(tx.Exec(`INSERT INTO issue_comment_outbox (comment_id, issue_sync_item_id, delivery_key)
		VALUES (?, ?, ?) ON CONFLICT (comment_id) DO UPDATE SET revision = issue_comment_outbox.revision + 1`,
		commentID, mappingID, rand.Text()))
	return configID, err
}

// PushPendingComment is the low-latency path. A lost wakeup is harmless:
// every configured run also processes outstanding deliveries.
func (s *IssueSyncService) PushPendingComment(ctx context.Context, configID, commentID int) error {
	if err := s.deliverComment(ctx, nil, configID, commentID); err != nil {
		return s.recordSyncError(configID, fmt.Errorf("push comment %d: %w", commentID, err))
	}
	return nil
}

func (s *IssueSyncService) flushPendingComments(ctx context.Context, provider IssueProvider, configID, after int) (int, error) {
	rows, err := s.db.QueryContext(ctx, `
			SELECT q.comment_id FROM issue_comment_outbox q
			WHERE ? = (SELECT m.issue_sync_config_id FROM issue_sync_items m WHERE m.id = q.issue_sync_item_id)
			  AND q.comment_id > ?
			ORDER BY q.comment_id LIMIT 10`, configID, after)
	if err != nil {
		return 0, fmt.Errorf("list pending comments: %w", err)
	}
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("read pending comment: %w", err)
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate pending comments: %w", err)
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err := s.deliverComment(ctx, provider, configID, id); err != nil {
			return 0, fmt.Errorf("push comment %d: %w", id, err)
		}
	}
	if len(ids) == 10 {
		return ids[len(ids)-1], nil
	}
	return 0, nil
}

type commentDelivery struct {
	id, mappingID, issue, authorID, connectionID int
	revision, attempt                            int64
	key, repo, content                           string
	remoteID                                     sql.NullInt64
}

// The attempt number fences expired workers. The lease exceeds the request
// budget so a crash never leaves a comment permanently owned.
func (s *IssueSyncService) deliverComment(ctx context.Context, provider IssueProvider, configID, commentID int) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	d := commentDelivery{id: commentID}
	now := time.Now()
	err = s.db.QueryRowWriteContext(ctx, `
		UPDATE issue_comment_outbox SET attempts = attempts + 1, lease_until = ?
		WHERE comment_id = ? AND lease_until <= ?
		AND EXISTS (SELECT 1 FROM issue_sync_items m WHERE m.id = issue_comment_outbox.issue_sync_item_id AND m.issue_sync_config_id = ?)
		RETURNING issue_sync_item_id, delivery_key, revision, attempts`,
		now.Add(time.Minute).Unix(), commentID, now.Unix(), configID).Scan(&d.mappingID, &d.key, &d.revision, &d.attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("claim delivery: %w", err)
	}
	defer func() {
		if err != nil {
			_, releaseErr := s.db.ExecWrite(`UPDATE issue_comment_outbox SET lease_until = 0
				WHERE comment_id = ? AND attempts = ?`, d.id, d.attempt)
			err = errors.Join(err, releaseErr)
		}
	}()

	err = s.db.QueryRowContext(ctx, `
		SELECT m.github_issue_number, r.repository_name, wsc.id, c.author_id, c.content, link.github_comment_id
		FROM issue_sync_items m
		JOIN issue_sync_configs cfg ON cfg.id = m.issue_sync_config_id
		JOIN workspace_repositories r ON r.id = cfg.workspace_repository_id
		JOIN workspace_scm_connections wsc ON wsc.id = r.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		JOIN items i ON i.id = m.item_id AND i.workspace_id = wsc.workspace_id
		JOIN comments c ON c.item_id = i.id AND c.id = ?
		LEFT JOIN issue_sync_comments link ON link.issue_sync_item_id = m.id AND link.comment_id = c.id
		WHERE m.id = ? AND cfg.id = ? AND cfg.sync_enabled AND cfg.sync_comments AND r.is_active
		AND wsc.enabled AND `+repository.SCMWorkspaceEligibilitySQL+`
		AND NOT c.is_private AND c.author_id IS NOT NULL`, commentID, d.mappingID, configID).
		Scan(&d.issue, &d.repo, &d.connectionID, &d.authorID, &d.content, &d.remoteID)
	if errors.Is(err, sql.ErrNoRows) {
		return s.finishDelivery(ctx, d, 0)
	}
	if err != nil {
		return fmt.Errorf("read pending comment: %w", err)
	}
	if provider == nil {
		provider, err = s.issueProvider(ctx, d.connectionID)
		if err != nil {
			return err
		}
	}
	remoteID, err := s.sendComment(ctx, provider, d)
	if err != nil {
		return err
	}
	if remoteID <= 0 {
		return errors.New("provider returned an invalid comment ID")
	}
	return s.finishDelivery(ctx, d, remoteID)
}

// Only an uncertain create needs a thread read. The opaque marker survives a
// lost POST response or a local transaction failure after the remote write.
func (s *IssueSyncService) sendComment(ctx context.Context, provider IssueProvider, d commentDelivery) (int64, error) {
	owner, repo, ok := strings.Cut(d.repo, "/")
	if !ok {
		return 0, fmt.Errorf("invalid repository name: %s", d.repo)
	}
	author := "Windshift"
	if s.userService != nil {
		user, err := s.userService.GetByID(d.authorID)
		if err != nil {
			return 0, fmt.Errorf("load comment author: %w", err)
		}
		author = strings.TrimSpace(user.FullName)
		if author == "" {
			author = user.Username
		}
	}
	marker := "<!-- windshift-comment:" + d.key + " -->"
	body := fmt.Sprintf("**%s** commented in Windshift:\n\n%s\n\n%s", author, d.content, marker)
	id := d.remoteID.Int64
	if !d.remoteID.Valid && d.attempt > 1 {
		comments, err := provider.ListIssueComments(ctx, owner, repo, d.issue)
		if err != nil {
			return 0, fmt.Errorf("reconcile previous delivery: %w", err)
		}
		for _, comment := range comments {
			if strings.HasSuffix(strings.TrimSpace(comment.Body), marker) {
				if comment.Body == body {
					return comment.ID, nil
				}
				id = comment.ID
				break
			}
		}
	}
	if id == 0 {
		return provider.CreateIssueComment(ctx, owner, repo, d.issue, body)
	}
	return id, provider.UpdateIssueComment(ctx, owner, repo, d.issue, id, body)
}

// A newer edit keeps its outbox row and inherits the newly linked remote ID.
func (s *IssueSyncService) finishDelivery(ctx context.Context, d commentDelivery, remoteID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin comment delivery: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var revision int64
	err = tx.QueryRowWriteContext(ctx, `UPDATE issue_comment_outbox SET lease_until = 0
		WHERE comment_id = ? AND attempts = ? RETURNING revision`, d.id, d.attempt).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("release comment delivery: %w", err)
	}
	if remoteID != 0 && !d.remoteID.Valid {
		now := time.Now()
		if err := requireSyncWrite(tx.ExecContext(ctx, `INSERT INTO issue_sync_comments
			(issue_sync_item_id, comment_id, github_comment_id, github_updated_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`, d.mappingID, d.id, remoteID, now, now, now)); err != nil {
			return fmt.Errorf("track delivered comment: %w", err)
		}
	}
	if revision == d.revision {
		if err := requireSyncWrite(tx.ExecContext(ctx, "DELETE FROM issue_comment_outbox WHERE comment_id = ?", d.id)); err != nil {
			return fmt.Errorf("acknowledge comment delivery: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit comment delivery: %w", err)
	}
	return nil
}
