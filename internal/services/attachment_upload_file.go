package services

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"windshift/internal/blobstore"
	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/services/attachmentjson"
)

// AttachmentMultipartOverheadBytes bounds the multipart framing around a
// single uploaded file: boundary markers, part headers, and the small
// accompanying form fields (entity type, category, ...). HTTP handlers cap the
// request body at the effective file limit plus this allowance so a file
// exactly at the configured limit is not rejected by its own framing.
const AttachmentMultipartOverheadBytes = 1 << 20

type attachmentFileInput struct {
	originalFilename string
	data             []byte
	staged           blobstore.Object
	validationSize   int64
}

func (in attachmentFileInput) size() int64 {
	if in.staged != nil {
		return in.staged.Size()
	}
	return int64(len(in.data))
}

func (in attachmentFileInput) reader() io.ReadSeeker {
	if in.staged != nil {
		return in.staged
	}
	return bytes.NewReader(in.data)
}

// validateContent reads only the MIME prefix unless the extension requires
// JSON validation. In that case feed the prefix and the rest of the same
// stream to the validator before rewinding it for storage.
func (in attachmentFileInput) validateContent(invalid error) (string, error) {
	if in.staged == nil {
		media, err := verifyAttachmentFileContent(in.data, in.originalFilename)
		if err != nil {
			return "", fmt.Errorf("%w: File content validation failed: %s", invalid, err.Error())
		}
		return media, nil
	}
	prefix := make([]byte, min(in.staged.Size(), 512))
	if _, err := io.ReadFull(in.staged, prefix); err != nil {
		return "", fmt.Errorf("read staged attachment: %w", err)
	}
	var readErr error
	media, err := verifyAttachmentType(prefix, in.originalFilename, func() bool {
		var valid bool
		valid, readErr = attachmentjson.Document(io.MultiReader(bytes.NewReader(prefix), in.staged))
		return valid
	})
	if readErr != nil {
		return "", fmt.Errorf("read staged attachment: %w", readErr)
	}
	if err != nil {
		return "", fmt.Errorf("%w: File content validation failed: %s", invalid, err.Error())
	}
	_, err = in.staged.Seek(0, io.SeekStart)
	return media, err
}

type attachmentValidationErrors struct {
	disabled error
	invalid  error
}

type storedAttachmentFile struct {
	*AttachmentUpload
	filename string
	mimeType string
	size     int64
}

func validateAttachmentUpload(db database.Database, enabled bool, input attachmentFileInput, uploadErrors attachmentValidationErrors) (string, error) {
	if !enabled {
		return "", uploadErrors.disabled
	}
	settings, err := LoadAttachmentSettings(db)
	if err != nil {
		return "", fmt.Errorf("get attachment settings: %w", err)
	}
	return validateAttachmentFile(settings, input, uploadErrors)
}

func ValidateEmailAttachment(settings *models.AttachmentSettings, filename string, data []byte) (string, error) {
	return validateAttachmentFile(settings, attachmentFileInput{
		originalFilename: filename, data: data, validationSize: int64(len(data)),
	}, attachmentValidationErrors{disabled: ErrItemAttachmentDisabled, invalid: ErrItemAttachmentInvalid})
}

func validateAttachmentFile(settings *models.AttachmentSettings, input attachmentFileInput, uploadErrors attachmentValidationErrors) (string, error) {
	if !settings.Enabled {
		return "", uploadErrors.disabled
	}
	if input.validationSize > settings.MaxFileSize || input.size() > settings.MaxFileSize {
		return "", fmt.Errorf("%w: File too large. Maximum size: %d bytes", uploadErrors.invalid, settings.MaxFileSize)
	}
	if strings.TrimSpace(input.originalFilename) == "" {
		return "", fmt.Errorf("%w: filename is required", uploadErrors.invalid)
	}
	if input.size() <= 0 {
		return "", fmt.Errorf("%w: file is empty", uploadErrors.invalid)
	}
	if err := validateAttachmentFileExtension(input.originalFilename); err != nil {
		return "", fmt.Errorf("%w: %s", uploadErrors.invalid, err.Error())
	}
	detectedMimeType, err := input.validateContent(uploadErrors.invalid)
	if err != nil {
		return "", err
	}
	if message := disallowedAttachmentMimeMessage(settings.AllowedMimeTypes, detectedMimeType); message != "" {
		return "", fmt.Errorf("%w: %s", uploadErrors.invalid, message)
	}
	return detectedMimeType, nil
}

func (s *AttachmentService) storeAttachmentFile(ctx context.Context, store *blobstore.Store, collection, entityType string, entityID int, input attachmentFileInput, mimeType string) (storedAttachmentFile, error) {
	filename, err := generateAttachmentFilename(input.originalFilename)
	if err != nil {
		return storedAttachmentFile{}, fmt.Errorf("generate filename: %w", err)
	}
	entityPart := strconv.Itoa(entityID)
	storedPath := store.Path(collection, entityPart, filename)
	thumbnailName := strings.TrimSuffix(filename, filepath.Ext(filename)) + ".thumb.jpg"
	thumbnailPath := store.Path(collection, entityPart, thumbnailName)
	reader := input.reader()
	upload, err := s.StoreUpload(ctx, store, storedPath, thumbnailPath, reader, input.size(), mimeType)
	if err != nil {
		return storedAttachmentFile{}, fmt.Errorf("save file: %w", err)
	}
	stored := storedAttachmentFile{AttachmentUpload: upload, filename: filename, mimeType: mimeType, size: input.size()}
	if !strings.HasPrefix(mimeType, "image/") {
		return stored, nil
	}

	thumbnail, err := generateAttachmentThumbnailJPEG(reader)
	if err != nil {
		slog.Warn("failed to generate attachment thumbnail",
			slog.String("component", "attachments"),
			slog.String("entity_type", entityType),
			slog.Any("error", err))
		return stored, nil
	}
	if err := stored.StoreThumbnail(ctx, thumbnail); err != nil {
		slog.Warn("failed to store attachment thumbnail",
			slog.String("component", "attachments"),
			slog.String("entity_type", entityType),
			slog.Any("error", err))
	}
	return stored, nil
}

func newAttachmentUploadResponse(attachmentID int64, entityID int, originalFilename string, uploaderID *int, stored storedAttachmentFile) models.AttachmentUploadResponse {
	return models.AttachmentUploadResponse{
		Success: true,
		Message: "File uploaded successfully",
		Attachment: models.Attachment{
			ID:               int(attachmentID),
			ItemID:           &entityID,
			Filename:         stored.filename,
			OriginalFilename: originalFilename,
			MimeType:         stored.mimeType,
			FileSize:         stored.size,
			UploadedBy:       uploaderID,
			HasThumbnail:     stored.hasThumbnail,
			CreatedAt:        time.Now(),
		},
	}
}
