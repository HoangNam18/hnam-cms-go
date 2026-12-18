package content

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

type DatabaseStatus struct {
	UserVersion       int    `json:"user_version"`
	ExpectedVersion   int    `json:"expected_version"`
	PendingMigrations bool   `json:"pending_migrations"`
	JournalMode       string `json:"journal_mode"`
	Articles          int64  `json:"articles"`
	Revisions         int64  `json:"revisions"`
}

// Maintenance commands must not create the source file or migrate it.
func openReadOnly(path string) (*sql.DB, error) {
	file, err := databaseURL(path)
	if err != nil {
		return nil, err
	}
	file.RawQuery = "mode=ro&_pragma=busy_timeout(5000)"
	return sql.Open("sqlite", file.String())
}

// InspectDatabase reads all counts and the schema version in one snapshot.
func InspectDatabase(ctx context.Context, path string) (DatabaseStatus, error) {
	var status DatabaseStatus
	db, err := openReadOnly(path)
	if err != nil {
		return status, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return status, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&status.UserVersion); err != nil {
		return status, err
	}
	status.ExpectedVersion = schemaVersion
	status.PendingMigrations = status.UserVersion < schemaVersion
	if err := tx.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&status.JournalMode); err != nil {
		return status, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM articles").Scan(&status.Articles); err != nil {
		return status, err
	}
	// Version 1 stored content directly in articles.
	if status.UserVersion >= 2 {
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM article_revisions").Scan(&status.Revisions); err != nil {
			return status, err
		}
	}
	return status, nil
}

// Backup creates a new SQLite snapshot and checks the copy before returning.
func Backup(ctx context.Context, path, out string) error {
	db, err := openReadOnly(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return err
	}
	// VACUUM INTO accepts an empty file. Reserve it exclusively so even an
	// existing zero-byte destination is protected.
	file, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			os.Remove(out)
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", out); err != nil {
		return fmt.Errorf("create backup: %w", err)
	}
	snapshot, err := openReadOnly(out)
	if err != nil {
		return err
	}
	defer snapshot.Close()
	var result string
	if err := snapshot.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("verify backup: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("backup integrity check failed: %s", result)
	}
	complete = true
	return nil
}
