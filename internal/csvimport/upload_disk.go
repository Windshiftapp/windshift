//go:build !js

package csvimport

import (
	"context"
	"io"
	"os"
	"path/filepath"
)

// The native staging directory already persists across requests and restarts.
func persistUpload(context.Context, string, int64) error { return nil }

// OpenUpload reads a file staged by StageUploadContext.
func OpenUpload(path string) (io.ReadCloser, error) {
	return os.Open(path) //nolint:gosec // Callers check upload ownership before resolving the server-generated path.
}

// RemoveUpload removes a staged file and its private upload directory.
func RemoveUpload(path string) error {
	if filepath.Base(path) != "upload.csv" {
		return ErrUploadNotFound
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(filepath.Dir(path)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
