package jiraimport

import (
	"context"
	"fmt"

	"windshift/internal/jira"
	"windshift/internal/services"
)

const itemReferenceBatchSize = 500

type importedText struct {
	id      int
	content string
}

// RewriteIssueURLs points Jira issue URLs in the descriptions and comments of
// this import at the imported work items. Issues outside the import keep their
// Jira URL. It runs after every issue is mapped, because an issue can refer to
// one that is imported later, and returns the number of changed texts.
func (s *Service) RewriteIssueURLs(ctx context.Context, jobID string) (int, error) {
	var instanceURL string
	if err := s.db.QueryRow(`
		SELECT c.instance_url
		FROM jira_import_jobs j
		JOIN jira_import_connections c ON c.id = j.connection_id
		WHERE j.id = ?
	`, jobID).Scan(&instanceURL); err != nil {
		return 0, fmt.Errorf("load Jira instance URL: %w", err)
	}
	rewriter := jira.NewIssueURLRewriter(instanceURL)
	if rewriter == nil {
		return 0, nil
	}
	references, err := s.importedItemReferences(jobID)
	if err != nil {
		return 0, fmt.Errorf("load imported Jira item references: %w", err)
	}
	resolve := func(issueKey string) (jira.ItemReference, bool) {
		ref, ok := references[issueKey]
		return ref, ok
	}

	descriptions, err := s.rewriteImportedTexts(ctx, jobID, `
		SELECT i.id, i.description FROM items i
		WHERE i.id > ? AND i.description LIKE '%/browse/%' AND EXISTS (
			SELECT 1 FROM jira_import_id_mappings m
			WHERE m.job_id = ? AND m.entity_type = 'item' AND m.windshift_id = i.id
		)
		ORDER BY i.id LIMIT ?
	`, rewriter, resolve, s.replaceImportedDescription)
	if err != nil {
		return descriptions, fmt.Errorf("rewrite Jira URLs in descriptions: %w", err)
	}
	comments, err := s.rewriteImportedTexts(ctx, jobID, `
		SELECT c.id, c.content FROM comments c
		WHERE c.id > ? AND c.content LIKE '%/browse/%' AND EXISTS (
			SELECT 1 FROM jira_import_id_mappings m
			WHERE m.job_id = ? AND m.entity_type = 'comment' AND m.windshift_id = c.id
		)
		ORDER BY c.id LIMIT ?
	`, rewriter, resolve, services.NewCommentService(s.db).ReplaceImportedContent)
	if err != nil {
		return descriptions + comments, fmt.Errorf("rewrite Jira URLs in comments: %w", err)
	}
	return descriptions + comments, nil
}

// importedItemReferences maps Jira issue keys to every item imported over the
// job's connection. Items of the current job win over those of earlier jobs.
func (s *Service) importedItemReferences(jobID string) (map[string]jira.ItemReference, error) {
	rows, err := s.db.Query(`
		SELECT m.jira_key, w.key, i.workspace_item_number, i.workspace_id, i.id
		FROM jira_import_id_mappings m
		JOIN jira_import_jobs j ON j.id = m.job_id
		JOIN jira_import_jobs current_job ON current_job.id = ? AND current_job.connection_id = j.connection_id
		JOIN items i ON i.id = m.windshift_id
		JOIN workspaces w ON w.id = i.workspace_id
		WHERE m.entity_type = 'item' AND m.jira_key IS NOT NULL AND j.status <> 'data_deleted'
		ORDER BY CASE WHEN m.job_id = current_job.id THEN 1 ELSE 0 END, m.id
	`, jobID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	references := make(map[string]jira.ItemReference)
	for rows.Next() {
		var issueKey, workspaceKey string
		var number, workspaceID, itemID int
		if err := rows.Scan(&issueKey, &workspaceKey, &number, &workspaceID, &itemID); err != nil {
			return nil, err
		}
		references[issueKey] = jira.ItemReference{
			Key:  fmt.Sprintf("%s-%d", workspaceKey, number),
			Path: fmt.Sprintf("/workspaces/%d/items/%d", workspaceID, itemID),
		}
	}
	return references, rows.Err()
}

func (s *Service) rewriteImportedTexts(
	ctx context.Context,
	jobID, query string,
	rewriter *jira.IssueURLRewriter,
	resolve func(string) (jira.ItemReference, bool),
	replace func(id int, previous, content string) (bool, error),
) (int, error) {
	changed, lastID := 0, 0
	for {
		if err := ctx.Err(); err != nil {
			return changed, err
		}
		texts, err := s.importedTexts(query, lastID, jobID)
		if err != nil {
			return changed, err
		}
		for _, text := range texts {
			lastID = text.id
			content := rewriter.Rewrite(text.content, resolve)
			if content == text.content {
				continue
			}
			replaced, err := replace(text.id, text.content, content)
			if err != nil {
				return changed, err
			}
			if replaced {
				changed++
			}
		}
		if len(texts) < itemReferenceBatchSize {
			return changed, nil
		}
	}
}

func (s *Service) importedTexts(query string, afterID int, jobID string) ([]importedText, error) {
	rows, err := s.db.Query(query, afterID, jobID, itemReferenceBatchSize)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	texts := make([]importedText, 0, itemReferenceBatchSize)
	for rows.Next() {
		var text importedText
		if err := rows.Scan(&text.id, &text.content); err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}
	return texts, rows.Err()
}

func (s *Service) replaceImportedDescription(itemID int, previous, description string) (bool, error) {
	replaced, err := s.items.ReplaceDescriptionDirect(itemID, previous, description)
	if replaced {
		services.PublishItemChange(itemID)
	}
	return replaced, err
}
