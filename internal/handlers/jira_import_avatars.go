package handlers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"windshift/internal/jira"
	"windshift/internal/jiraimport"
	"windshift/internal/services"
	"windshift/internal/utils"

	"uuid"

	_ "golang.org/x/image/webp"
)

const (
	// jiraAvatarHostSuffix covers the regional hosts of Atlassian's avatar
	// service, e.g. avatar-management--avatars.us-west-2.prod.public.atl-paas.net.
	jiraAvatarHostSuffix = ".atl-paas.net"
	jiraAvatarTimeout    = 10 * time.Second
	jiraAvatarMaxBytes   = 1 << 20
	// jiraAvatarMaxUnreachable is how many requests may get no response before
	// the remaining avatars are skipped.
	jiraAvatarMaxUnreachable = 3
)

// jiraAvatarExtensions lists the raster formats accepted for imported avatars.
var jiraAvatarExtensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// errJiraAvatarHostUnreachable marks a request that got no response at all, as
// opposed to a single avatar that is missing or invalid.
var errJiraAvatarHostUnreachable = errors.New("avatar host unreachable")

// jiraHostedAvatar reports whether raw is served by Atlassian's avatar service
// and whether it is a generated placeholder instead of a user's own picture.
// Avatars on other hosts, such as Gravatar, are left alone.
func jiraHostedAvatar(raw string) (hosted, placeholder bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.User != nil ||
		!strings.HasSuffix(strings.ToLower(u.Hostname()), jiraAvatarHostSuffix) {
		return false, false
	}
	return true, strings.HasPrefix(u.Path, "/initials/") || strings.HasPrefix(u.Path, "/default/")
}

// importUserAvatars copies the Atlassian-hosted avatars of an import's users
// into attachment storage. The page CSP does not allow the avatar host, and the
// links stop working once the Jira site is gone. It runs once at the end of the
// import and gives up when the host cannot be reached. A user whose download
// failed keeps the link, so a later import can retry it.
func (h *JiraImportHandler) importUserAvatars(ctx context.Context, jobID string) {
	if !h.storage.Enabled() {
		return
	}
	avatars, err := h.imports.ExternalUserAvatars(ctx, jobID)
	if err != nil {
		slog.Error("Failed to list Jira avatars", slog.String("component", "jira"), slog.Any("error", err))
		return
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var unreachable atomic.Int32
	jiraParallel(ctx, h.importConcurrency, len(avatars), func(ctx context.Context, i int) {
		err := h.importUserAvatar(ctx, avatars[i])
		if err == nil || ctx.Err() != nil {
			return
		}
		slog.Warn("Failed to import Jira avatar", slog.String("component", "jira"),
			slog.Int("userID", avatars[i].UserID), slog.Any("error", err))
		if errors.Is(err, errJiraAvatarHostUnreachable) && unreachable.Add(1) >= jiraAvatarMaxUnreachable {
			cancel()
		}
	})
}

// importUserAvatar replaces one user's Atlassian avatar link with a local
// copy. Placeholders are cleared so that Windshift shows its own initials. An
// avatar the user changed in the meantime is kept.
func (h *JiraImportHandler) importUserAvatar(ctx context.Context, avatar jiraimport.UserAvatar) error {
	hosted, placeholder := jiraHostedAvatar(avatar.URL)
	if !hosted {
		return nil
	}
	if placeholder {
		_, err := h.imports.ReplaceUserAvatarURL(avatar.UserID, avatar.URL, "")
		return err
	}

	return h.importJiraAvatar(ctx, avatar.URL, nil, "avatar", &avatar.UserID, func(_ int, localURL string) (bool, error) {
		return h.imports.ReplaceUserAvatarURL(avatar.UserID, avatar.URL, localURL)
	})
}

// importJiraAvatar removes the attachment and its blob unless the owner accepts it.
func (h *JiraImportHandler) importJiraAvatar(ctx context.Context, source string, site jira.Client, kind string, uploader *int, attach func(int, string) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, jiraAvatarTimeout)
	defer cancel()
	body, err := h.openJiraAvatar(ctx, source, site)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	data, mimeType, err := readJiraAvatar(body)
	if err != nil {
		return err
	}
	filename := uuid.New().String() + jiraAvatarExtensions[mimeType]
	storedPath := h.storage.Path("avatars", filename)
	size := int64(len(data))
	if err = h.storage.Put(ctx, storedPath, bytes.NewReader(data), size, mimeType); err != nil {
		return fmt.Errorf("store avatar: %w", err)
	}

	attachments := services.NewAttachmentService(h.db)
	attachmentID, err := attachments.CreateRecord(services.CreateAttachmentParams{
		EntityType:       kind,
		Filename:         filename,
		OriginalFilename: "avatar" + jiraAvatarExtensions[mimeType],
		FilePath:         storedPath,
		MimeType:         mimeType,
		FileSize:         size,
		UploadedBy:       uploader,
		Category:         kind,
	})
	if err != nil {
		return errors.Join(err, h.storage.Remove(context.WithoutCancel(ctx), storedPath))
	}

	replaced, err := attach(int(attachmentID), fmt.Sprintf("/api/attachments/%d/download", attachmentID))
	if err != nil || !replaced {
		_, deleteErr := attachments.DeleteRecord(int(attachmentID))
		return errors.Join(err, deleteErr, h.storage.Remove(context.WithoutCancel(ctx), storedPath))
	}
	return nil
}

// openJiraAvatar uses the authenticated client only for a verified site URL.
func (h *JiraImportHandler) openJiraAvatar(ctx context.Context, avatarURL string, site jira.Client) (io.ReadCloser, error) {
	if site != nil {
		body, _, err := site.DownloadAttachment(ctx, "", avatarURL)
		return body, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, avatarURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := h.avatarClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errJiraAvatarHostUnreachable, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("download avatar: unexpected status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func readJiraAvatar(body io.Reader) (data []byte, mimeType string, err error) {
	data, err = io.ReadAll(io.LimitReader(body, jiraAvatarMaxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("download avatar: %w", err)
	}
	if len(data) > jiraAvatarMaxBytes {
		return nil, "", fmt.Errorf("download avatar: larger than %d bytes", jiraAvatarMaxBytes)
	}
	mimeType = http.DetectContentType(data)
	if jiraAvatarExtensions[mimeType] == "" {
		return nil, "", fmt.Errorf("download avatar: unsupported content type %q", mimeType)
	}
	if err := utils.EnsureImageDimensionsBounded(bytes.NewReader(data), 4096*4096); err != nil {
		return nil, "", fmt.Errorf("invalid avatar: %w", err)
	}
	return data, mimeType, nil
}
