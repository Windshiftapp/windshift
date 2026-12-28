package blobstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// stagingDirName is the directory under the storage root that holds objects
// still being assembled. Its files are not stored blobs, so usage accounting
// skips it.
const stagingDirName = ".staging"

const stagingFilePattern = "windshift-attachment-*"

// CreateStagingFile opens a temporary file for assembling an object before Put.
// It lives on the attachment volume because the OS temp directory is often a
// small tmpfs that cannot hold a large attachment. An S3 store uses its local
// root when that is writable and the OS temp directory otherwise. The caller
// closes and removes the file.
func (s *Store) CreateStagingFile() (*os.File, error) {
	if !s.Enabled() {
		return nil, errors.New("attachment storage is not enabled")
	}
	if s.stagingRoot != "" {
		file, err := createStagingFileUnder(s.stagingRoot)
		if err == nil || s.kind == "local" {
			return file, err
		}
	}
	return os.CreateTemp("", stagingFilePattern)
}

// ClearStaging removes staging files left behind by a process that stopped
// before it could clean up. Call it at startup, before anything stages a file.
func (s *Store) ClearStaging() error {
	if !s.Enabled() || s.stagingRoot == "" {
		return nil
	}
	leftovers, err := filepath.Glob(filepath.Join(s.stagingRoot, stagingDirName, stagingFilePattern))
	if err != nil {
		return fmt.Errorf("list staging files: %w", err)
	}
	var failures []error
	for _, leftover := range leftovers {
		if err := os.Remove(leftover); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func createStagingFileUnder(root string) (*os.File, error) {
	dir := filepath.Join(root, stagingDirName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	return os.CreateTemp(dir, stagingFilePattern)
}
