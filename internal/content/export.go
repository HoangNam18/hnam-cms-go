package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
)

//go:embed export.sql
var exportQuery string

// ExportJSON reads a single snapshot without opening the database for migration.
func ExportJSON(ctx context.Context, path string) (string, error) {
	if path == "" {
		return "", errors.New("SQLite database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	file := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", file.String())
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return "", err
	}
	if version != 6 {
		return "", fmt.Errorf("export-json requires SQLite schema version 6, found %d", version)
	}
	var snapshot string
	err = tx.QueryRowContext(ctx, exportQuery).Scan(&snapshot)
	return snapshot, err
}
