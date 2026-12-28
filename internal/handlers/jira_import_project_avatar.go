package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"windshift/internal/jira"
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
	raw := project.AvatarURLs["48x48"]
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("invalid project avatar URL")
	}
	if hosted, _ := jiraHostedAvatar(raw); hosted {
		client = nil
	} else {
		instance, err := h.imports.JobInstanceURL(jobID)
		if err != nil {
			return err
		}
		site, err := url.Parse(instance)
		if err != nil || site.Scheme != u.Scheme || !strings.EqualFold(site.Host, u.Host) {
			return errors.New("project avatar outside the Jira site")
		}
	}

	var uploadedBy *int
	if createdByUserID > 0 {
		uploadedBy = &createdByUserID
	}
	query := u.Query()
	query.Set("format", "png")
	query.Set("size", "xlarge")
	u.RawQuery = query.Encode()
	return h.importJiraAvatar(ctx, u.String(), client, "workspace_avatar", uploadedBy, func(id int, avatar string) (bool, error) {
		return h.imports.SetProjectAvatar(jobID, projectKey, workspaceID, id, avatar)
	})
}
