package csvimport

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"windshift/internal/blobstore"
)

// Staged CSVs are separate from user attachments. Only server-generated
// upload IDs can address this bucket. D1 still owns authorization and leases.
func uploadObject(path string) (*blobstore.Store, string, error) {
	id := filepath.Base(filepath.Dir(path))
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil || filepath.Base(path) != "upload.csv" {
		return nil, "", ErrUploadNotFound
	}
	store, err := blobstore.NewR2("IMPORTS")
	return store, id + ".csv", err
}

func persistUpload(ctx context.Context, path string, size int64) error {
	store, key, err := uploadObject(path)
	if err != nil {
		return err
	}
	file, err := os.Open(path) //nolint:gosec // Path is created by StageUploadContext.
	if err != nil {
		return err
	}
	err = store.Put(ctx, key, file, size, "text/csv")
	_ = file.Close()
	if err == nil {
		_ = os.Remove(path)
		_ = os.Remove(filepath.Dir(path))
	}
	return err
}

// OpenUpload reads the local preview during upload and streams from R2
// afterwards, including when the job runs in a new Worker instance.
func OpenUpload(path string) (io.ReadCloser, error) {
	file, err := os.Open(path) //nolint:gosec // Only used for the server-generated CSV staging path.
	if err == nil {
		return file, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	store, key, err := uploadObject(path)
	if err != nil {
		return nil, err
	}
	return store.Open(context.Background(), key)
}

// RemoveUpload releases the object once its job completes or its draft expires.
func RemoveUpload(path string) error {
	store, key, err := uploadObject(path)
	if err != nil {
		return err
	}
	return store.Remove(context.Background(), key)
}
