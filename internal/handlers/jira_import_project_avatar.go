package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"windshift/internal/jira"
	"windshift/internal/services"
)

// importProjectAvatar stores a Jira project's icon as the avatar of the
// workspace created for it. The file is recorded as an imported attachment, so
// deleting the import's data removes it as well.
func (h *JiraImportHandler) importProjectAvatar(
	ctx context.Context, jobID, projectKey string, workspaceID, createdByUserID int, client jira.Client,
) error {
	if !h.storage.Enabled() {
		return nil
	}
	project, err := client.GetProject(ctx, projectKey)
	if err != nil {
		return fmt.Errorf("load project: %w", err)
	}
	avatarURL, err := jiraProjectAvatarURL(project.AvatarURLs["48x48"])
	if err != nil || avatarURL == "" {
		return err
	}

	const filename = "project-avatar.png"
	storedPath, storedFilename, mimeType, size, err := h.storeJiraAttachment(
		ctx, jira.JiraAttachment{Filename: filename, Content: avatarURL}, client)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(mimeType, "image/") {
		h.removeUnrecordedJiraFiles(ctx, storedPath)
		return fmt.Errorf("unsupported content type %q", mimeType)
	}

	var uploadedBy *int
	if createdByUserID > 0 {
		uploadedBy = &createdByUserID
	}
	attachments := services.NewAttachmentService(h.db)
	attachmentID, err := attachments.CreateRecord(services.CreateAttachmentParams{
		EntityType:       "workspace_avatar",
		Filename:         storedFilename,
		OriginalFilename: filename,
		FilePath:         storedPath,
		MimeType:         mimeType,
		FileSize:         size,
		UploadedBy:       uploadedBy,
		Category:         "workspace_avatar",
	})
	if err != nil {
		h.removeUnrecordedJiraFiles(ctx, storedPath)
		return err
	}
	if err := h.recordMapping(jobID, "attachment", "project-avatar:"+projectKey, projectKey, int(attachmentID), nil); err != nil {
		_, deleteErr := attachments.DeleteRecord(int(attachmentID))
		h.removeUnrecordedJiraFiles(ctx, storedPath)
		return errors.Join(err, deleteErr)
	}

	avatar := fmt.Sprintf("/api/attachments/%d/download", attachmentID)
	_, err = services.NewWorkspaceService(h.db).Update(services.UpdateWorkspaceParams{
		ID:        workspaceID,
		AvatarURL: services.NullableUpdate[string]{Present: true, Value: &avatar},
	})
	return err
}

// jiraProjectAvatarURL asks Jira for the largest PNG variant of a project icon.
// Jira serves its built-in icons as SVG by default, which workspace avatars do
// not accept.
func jiraProjectAvatarURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse project avatar URL: %w", err)
	}
	query := u.Query()
	query.Set("format", "png")
	query.Set("size", "xlarge")
	u.RawQuery = query.Encode()
	return u.String(), nil
}
