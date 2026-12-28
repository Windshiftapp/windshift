package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"windshift/internal/blobstore"
	"windshift/internal/operatorcontrols"
)

// AttachmentUpload owns the new objects until Commit or Discard. Callers
// still decide access, validation, file names and whether to make a preview.
type AttachmentUpload struct {
	service       *AttachmentService
	store         *blobstore.Store
	path          string
	thumbnailPath string
	hasThumbnail  bool
	reservation   string
	deferCleanup  bool
}

// StoreUpload writes the original. Both keys must be freshly generated.
// Pass an empty preview key when this upload cannot have a thumbnail.
// R2 keys are reserved in D1 and marked with the same upload ID for recovery.
func (s *AttachmentService) StoreUpload(ctx context.Context, store *blobstore.Store, filePath, thumbnailPath string, reader io.Reader, size int64, mimeType string) (*AttachmentUpload, error) {
	u := &AttachmentUpload{service: s, store: store, path: filePath, thumbnailPath: thumbnailPath}
	if store.Backend() == "r2" {
		u.reservation = rand.Text()
		if _, err := s.db.ExecWrite(`INSERT INTO windshift_uploads (id, file_path, thumbnail_path)
			VALUES (?, ?, ?)`, u.reservation, filePath, thumbnailPath); err != nil {
			return nil, fmt.Errorf("reserve attachment: %w", err)
		}
	}
	if err := u.put(ctx, filePath, reader, size, mimeType); err != nil {
		u.release()
		return nil, err
	}
	return u, nil
}

// put retains the reservation if storage could not confirm publication.
// A quota refusal occurs before the write.
func (u *AttachmentUpload) put(ctx context.Context, key string, reader io.Reader, size int64, mimeType string) error {
	if u.reservation != "" {
		ctx = blobstore.WithUploadID(ctx, u.reservation)
	}
	err := u.store.Put(ctx, key, reader, size, mimeType)
	var limit *operatorcontrols.LimitError
	if err != nil && !errors.As(err, &limit) {
		u.deferCleanup = true
	}
	return err
}

// StoreThumbnail links the preview only after storage has confirmed it.
func (u *AttachmentUpload) StoreThumbnail(ctx context.Context, jpeg []byte) error {
	if u.thumbnailPath == "" {
		return errors.New("no thumbnail path reserved")
	}
	if err := u.put(ctx, u.thumbnailPath, bytes.NewReader(jpeg), int64(len(jpeg)), "image/jpeg"); err != nil {
		return err
	}
	u.hasThumbnail = true
	return nil
}

// Commit inserts the row with the paths we actually stored. A failed
// insert can only be compensated after confirming it did not commit.
func (u *AttachmentUpload) Commit(ctx context.Context, params CreateAttachmentParams) (int64, error) {
	params.FilePath = u.path
	params.HasThumbnail = u.hasThumbnail
	params.ThumbnailPath = ""
	if u.hasThumbnail {
		params.ThumbnailPath = u.thumbnailPath
	}
	id, err := u.service.createRecord(params, u.reservation)
	switch {
	case err == nil:
		u.release()
	case !errors.Is(err, errAttachmentUnconfirmed):
		err = errors.Join(err, u.Discard(ctx))
	}
	return id, err
}

// Discard removes uncommitted files, including after canceled imports.
func (u *AttachmentUpload) Discard(ctx context.Context) error {
	ctx = context.WithoutCancel(ctx)
	err := u.store.Remove(ctx, u.path)
	if u.hasThumbnail {
		err = errors.Join(err, u.store.Remove(ctx, u.thumbnailPath))
	}
	if err == nil {
		u.release()
	}
	return err
}

func (u *AttachmentUpload) release() {
	if u.reservation == "" || u.deferCleanup {
		return
	}
	if _, err := u.service.db.ExecWrite("DELETE FROM windshift_uploads WHERE id = ?", u.reservation); err != nil {
		slog.Warn("attachment cleanup deferred until restart", "component", "attachments")
	}
}

// SaveMissingThumbnail adds a freshly generated preview to an existing file.
func (s *AttachmentService) SaveMissingThumbnail(ctx context.Context, store *blobstore.Store, attachmentID int, key string, jpeg []byte) error {
	u, err := s.StoreUpload(ctx, store, key, "", bytes.NewReader(jpeg), int64(len(jpeg)), "image/jpeg")
	if err != nil {
		return err
	}
	if err = s.setThumbnail(attachmentID, key, u.reservation); err != nil {
		if u.reservation == "" {
			return errors.Join(err, u.Discard(ctx))
		}
		var linked bool
		if s.db.QueryRow("SELECT thumbnail_path = ? FROM attachments WHERE id = ?", key, attachmentID).Scan(&linked) != nil || !linked {
			return err
		}
	}
	u.release()
	return nil
}
