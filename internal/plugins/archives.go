//go:build !noplugins

package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"windshift/internal/repository"
)

// Allow for repacking the 32 MiB multipart upload and its stored license.
const maxStoredArchive = 34 << 20

// Save the validated installation, including its retained license and assets.
// Complete the object write before replacing a running plugin. On failure
// promoteStagedPlugin restores the old directory and keeps the old runtime.
func (m *Manager) saveArchive(name, dir string) error {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	if err := w.AddFS(os.DirFS(dir)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if buf.Len() > maxStoredArchive {
		return errors.New("repacked plugin exceeds archive limit")
	}
	return m.archives.Put(context.Background(), name+".zip", &buf, int64(buf.Len()), "application/zip")
}

// Restore only registered plugins. An orphaned object cannot register code.
// Reuse the upload checks without updating storage during every cold start.
func (m *Manager) restoreArchives() error {
	if m.db == nil {
		return errors.New("plugin archive storage requires a registry")
	}
	entries, err := repository.NewPluginRegistryRepository(m.db).List()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := m.restoreArchive(entry.Name, entry.Enabled); err != nil {
			m.logger.Warn("failed to restore plugin", "name", entry.Name, "error", err)
		}
	}
	return nil
}

func (m *Manager) restoreArchive(name string, enabled bool) error {
	if err := validatePluginName(name); err != nil {
		return err
	}
	obj, err := m.archives.Open(context.Background(), name+".zip")
	if err != nil {
		return err
	}
	defer func() { _ = obj.Close() }()
	if obj.Size() > maxStoredArchive {
		return fmt.Errorf("plugin archive exceeds %d bytes", maxStoredArchive)
	}
	data, err := io.ReadAll(io.LimitReader(obj, maxStoredArchive+1))
	if err != nil {
		return err
	}
	if int64(len(data)) != obj.Size() {
		return errors.New("plugin archive size mismatch")
	}
	if err := m.installArchive(name, data, nil, false); err != nil {
		return err
	}
	if !enabled {
		return m.DisablePlugin(name)
	}
	return nil
}
