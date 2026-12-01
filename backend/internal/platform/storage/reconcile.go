// Package reconciliation provides utilities for cleaning up orphaned photo
// files from the storage backend.
package storage

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
)

// Reconciler scans the photo storage directory and removes files that have no
// corresponding metadata record in the database.
type Reconciler struct {
	pool  *database.Pool
	store PhotoStorage
}

// NewReconciler creates a new reconciler.
func NewReconciler(pool *database.Pool, store PhotoStorage) *Reconciler {
	return &Reconciler{
		pool:  pool,
		store: store,
	}
}

// Run scans all files in the storage backend and removes orphaned ones.
// Returns the number of files scanned, removed, and errors encountered.
func (r *Reconciler) Run(ctx context.Context, logger *slog.Logger) (scanned, removed int, errs []error) {
	// Get all object keys from the database
	objectKeys, err := r.getAllObjectKeys(ctx)
	if err != nil {
		errs = append(errs, fmt.Errorf("query object keys: %w", err))
		return
	}

	keySet := make(map[string]struct{}, len(objectKeys))
	for _, key := range objectKeys {
		keySet[key] = struct{}{}
	}

	// Scan storage for orphaned files
	removed, errs = r.scanAndRemoveOrphans(ctx, logger, keySet)
	scanned = len(objectKeys) + removed

	return
}

// getAllObjectKeys returns all non-null object keys from the database.
func (r *Reconciler) getAllObjectKeys(ctx context.Context) ([]string, error) {
	q := sqlc.New(r.pool)

	rows, err := q.QueryContext(ctx, `
		SELECT DISTINCT object_key FROM item_photos
		WHERE object_key IS NOT NULL AND deleted_at IS NULL
	`)
	if err != nil {
		return nil, fmt.Errorf("query object keys: %w", err)
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scan object key: %w", err)
		}
		keys = append(keys, key)
	}

	return keys, nil
}

// scanAndRemoveOrphans scans the storage directory and removes files not in keySet.
func (r *Reconciler) scanAndRemoveOrphans(ctx context.Context, logger *slog.Logger, keySet map[string]struct{}) (removed int, errs []error) {
	// Walk the storage directory
	var orphanFiles []string

	switch store := r.store.(type) {
	case *LocalPhotoStorage:
		err := filepath.Walk(store.baseDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				errs = append(errs, fmt.Errorf("walk %s: %w", path, err))
				return nil
			}
			if info.IsDir() {
				return nil
			}

			// Get relative path from baseDir
			rel, err := filepath.Rel(store.baseDir, path)
			if err != nil {
				errs = append(errs, fmt.Errorf("rel path %s: %w", path, err))
				return nil
			}

			if _, exists := keySet[rel]; !exists {
				orphanFiles = append(orphanFiles, rel)
			}
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("walk storage: %w", err))
			return
		}
	default:
		// For other storage backends, skip reconciliation
		logger.Info("reconciliation not supported for this storage backend")
		return
	}

	// Remove orphaned files
	for _, rel := range orphanFiles {
		fullPath := filepath.Join(r.getBaseDir(), rel)
		if err := os.Remove(fullPath); err != nil {
			errs = append(errs, fmt.Errorf("remove %s: %w", rel, err))
			continue
		}
		removed++
		logger.Info("removed orphan file", "path", rel)
	}

	return
}

// getBaseDir extracts the base directory from the storage backend.
func (r *Reconciler) getBaseDir() string {
	switch store := r.store.(type) {
	case *LocalPhotoStorage:
		return store.baseDir
	default:
		return ""
	}
}

// CleanupEmptyDirs removes empty directories from the storage backend.
func (r *Reconciler) CleanupEmptyDirs(ctx context.Context, logger *slog.Logger) error {
	switch store := r.store.(type) {
	case *LocalPhotoStorage:
		return cleanupEmptyDirs(store.baseDir, logger)
	default:
		return nil
	}
}

// cleanupEmptyDirs recursively removes empty directories.
func cleanupEmptyDirs(dir string, logger *slog.Logger) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read dir %s: %w", dir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			subPath := filepath.Join(dir, entry.Name())
			if err := cleanupEmptyDirs(subPath, logger); err != nil {
				return err
			}
		}
	}

	// Check if directory is empty (don't remove base dir)
	entries, err = os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		// Don't remove the base directory itself
		if dir != "" {
			parent := filepath.Dir(dir)
			if parent != "" && parent != "." {
				_ = os.Remove(dir)
				logger.Info("removed empty directory", "path", dir)
			}
		}
	}

	return nil
}

// PathBuilder helps construct storage paths for photo files.
type PathBuilder struct {
	baseDir string
}

// NewPathBuilder creates a new path builder.
func NewPathBuilder(baseDir string) *PathBuilder {
	return &PathBuilder{baseDir: baseDir}
}

// ObjectKey returns the storage path for an original photo.
func (pb *PathBuilder) ObjectKey(userID, itemID, photoID string) string {
	return filepath.Join("users", userID, "items", itemID, photoID, "original.jpg")
}

// ThumbnailKey returns the storage path for a thumbnail.
func (pb *PathBuilder) ThumbnailKey(userID, itemID, photoID string) string {
	return filepath.Join("users", userID, "items", itemID, photoID, "thumbnail.jpg")
}

// NormalizeKey converts a storage key to a consistent format.
func NormalizeKey(key string) string {
	// Convert backslashes to forward slashes for consistency
	key = strings.ReplaceAll(key, "\\", "/")
	// Remove leading/trailing slashes
	key = strings.Trim(key, "/")
	return key
}
