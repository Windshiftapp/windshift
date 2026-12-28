//go:build !js

package server

import (
	"fmt"
	"log/slog"

	"windshift/internal/blobstore"
	"windshift/internal/config"
	"windshift/internal/database"
)

// New creates a new Server instance with the given configuration.
// It initializes all services and handlers but does not start listening.
func New(cfg Config) (*Server, error) {
	return newServer(cfg, openDatabase, newAttachmentStorage, Bindings{})
}

func openDatabase(cfg Config) (database.Database, error) {
	if cfg.DB.PostgresConn != "" {
		slog.Info("connecting to PostgreSQL database")
		db, err := database.NewDatabase("postgres", cfg.DB.PostgresConn, cfg.DB.MaxReadConns, cfg.DB.MaxWriteConns)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to PostgreSQL database: %w", err)
		}
		slog.Info("PostgreSQL database initialized", "max_read_conns", cfg.DB.MaxReadConns, "max_write_conns", cfg.DB.MaxWriteConns)
		return db, nil
	}
	slog.Info("connecting to SQLite database", "path", cfg.DB.SQLitePath)
	db, err := database.NewDatabase("sqlite3", cfg.DB.SQLitePath, cfg.DB.MaxReadConns, cfg.DB.MaxWriteConns)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to SQLite database: %w", err)
	}
	slog.Info("SQLite database initialized", "max_read_conns", cfg.DB.MaxReadConns, "max_write_conns", cfg.DB.MaxWriteConns, "mode", "WAL")
	return db, nil
}

// newAttachmentStorage builds the configured attachment blob backend. Local
// disk stays the zero-config default; S3 is opt-in via STORAGE_BACKEND=s3.
func newAttachmentStorage(cfg Config) (*blobstore.Store, error) {
	localPath := cfg.Storage.LocalPath
	if localPath == "" {
		localPath = cfg.AttachmentPath
	}
	switch cfg.Storage.Backend {
	case config.StorageBackendS3:
		return blobstore.NewS3(blobstore.S3Config{
			Endpoint:        cfg.Storage.S3.Endpoint,
			Bucket:          cfg.Storage.S3.Bucket,
			Region:          cfg.Storage.S3.Region,
			AccessKeyID:     cfg.Storage.S3.AccessKeyID,
			SecretAccessKey: cfg.Storage.S3.SecretAccessKey,
			Prefix:          cfg.Storage.S3.Prefix,
			ForcePathStyle:  cfg.Storage.S3.ForcePathStyle,
			LocalRoot:       localPath,
		})
	default:
		return blobstore.NewLocal(localPath), nil
	}
}
