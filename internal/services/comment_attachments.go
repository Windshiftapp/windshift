package services

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"windshift/internal/database"
)

var commentAttachmentURLPattern = regexp.MustCompile(`/api/(?:v2/)?attachments/(\d+)`)

// attachmentIDsInComment returns the distinct item attachment ids referenced by
// markdown image or file URLs in a comment body.
func attachmentIDsInComment(content string) []int {
	matches := commentAttachmentURLPattern.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[int]struct{}, len(matches))
	ids := make([]int, 0, len(matches))
	for _, match := range matches {
		id, err := strconv.Atoi(match[1])
		if err != nil || id <= 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// markCommentAttachmentsInternalTx hides every attachment on the comment's
// item that the comment content references. Internal notes must not leave
// pasted files visible to portal customers even if the upload itself was
// public before the note was toggled or submitted.
func markCommentAttachmentsInternalTx(tx database.Tx, itemID int, content string) error {
	ids := attachmentIDsInComment(content)
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, itemID)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := fmt.Sprintf(`
		UPDATE attachments
		SET is_internal = TRUE
		WHERE item_id = ?
		  AND id IN (%s)
		  AND (entity_type IS NULL OR entity_type = '' OR entity_type = 'item')
	`, strings.Join(placeholders, ","))
	if _, err := tx.Exec(query, args...); err != nil {
		return fmt.Errorf("mark comment attachments internal: %w", err)
	}
	return nil
}
