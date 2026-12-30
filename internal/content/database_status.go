package content

import (
	"context"
	"database/sql"
)

type DatabaseStatus struct {
	UserVersion       int    `json:"user_version"`
	ExpectedVersion   int    `json:"expected_version"`
	JournalMode       string `json:"journal_mode"`
	ArticleCount      int64  `json:"article_count"`
	RevisionCount     int64  `json:"revision_count"`
	PendingMigrations int    `json:"pending_migrations"`
}

// ReadDatabaseStatus inspects even an older database without running migrations.
func ReadDatabaseStatus(ctx context.Context, path string) (DatabaseStatus, error) {
	result := DatabaseStatus{ExpectedVersion: schemaVersion}
	db, err := openReadOnly(path)
	if err != nil {
		return result, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&result.UserVersion); err != nil {
		return result, err
	}
	if err := tx.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&result.JournalMode); err != nil {
		return result, err
	}
	if err := scanTableCount(ctx, tx, "articles", &result.ArticleCount); err != nil {
		return result, err
	}
	if err := scanTableCount(ctx, tx, "article_revisions", &result.RevisionCount); err != nil {
		return result, err
	}
	result.PendingMigrations = max(0, schemaVersion-result.UserVersion)
	return result, nil
}

// The table name always comes from this package, never from CLI arguments.
func scanTableCount(ctx context.Context, tx *sql.Tx, table string, count *int64) error {
	var exists bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)", table).Scan(&exists)
	if err != nil || !exists {
		return err
	}
	return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(count)
}
