package content

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// BackupDatabase publishes the destination only after the snapshot passes an integrity check.
func BackupDatabase(ctx context.Context, source, output string) error {
	if output == "" {
		return errors.New("-out is required")
	}
	destination, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(destination); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fmt.Errorf("backup destination already exists: %s", destination)
		}
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(destination), ".hnam-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()

	db, err := openReadOnly(source)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", stage.Name()); err != nil {
		return fmt.Errorf("create SQLite backup: %w", err)
	}
	backup, err := openReadOnly(stage.Name())
	if err != nil {
		return err
	}
	var integrity string
	err = backup.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity)
	closeErr := backup.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return err
	}
	if integrity != "ok" {
		return fmt.Errorf("backup integrity check failed: %s", integrity)
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	// Creating a hard link fails atomically if another process claimed the path.
	return os.Link(stage.Name(), destination)
}
