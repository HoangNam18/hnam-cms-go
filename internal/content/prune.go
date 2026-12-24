package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

//go:embed prune.sql
var pruneCandidatesSQL string

type revisionQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func openReadOnly(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("SQLite database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	return sql.Open("sqlite", file.String())
}

func pruneCandidates(ctx context.Context, q revisionQuery, slug string, keep int) ([]int64, error) {
	var article int64
	err := q.QueryRowContext(ctx, "SELECT id FROM articles WHERE slug = ?", slug).Scan(&article)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var hasNotes bool
	if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'revision_notes')").Scan(&hasNotes); err != nil {
		return nil, err
	}
	statement := pruneCandidatesSQL
	if hasNotes {
		statement = strings.Replace(statement, "ORDER BY r.id;", "AND NOT EXISTS (SELECT 1 FROM revision_notes n WHERE n.revision_id = r.id) ORDER BY r.id;", 1)
	}
	rows, err := q.QueryContext(ctx, statement, article, keep)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PruneRevisions preserves references from publication and scheduling records.
func PruneRevisions(ctx context.Context, path, slug string, keep int, dryRun bool) ([]int64, error) {
	if slug == "" || keep < 0 {
		return nil, fmt.Errorf("-slug and a non-negative -keep are required")
	}
	if dryRun {
		db, err := openReadOnly(path)
		if err != nil {
			return nil, err
		}
		defer db.Close()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		return pruneCandidates(ctx, tx, slug, keep)
	}

	store, err := Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids, err := pruneCandidates(ctx, tx, slug, keep)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return ids, nil
	}

	// SQLite holds the write lock until commit. Restore the deletion guard
	// before releasing it. A rollback restores both the rows and the trigger.
	var deleteGuard string
	if err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema
		WHERE type = 'trigger' AND name = 'article_revisions_immutable_delete'`).Scan(&deleteGuard); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DROP TRIGGER article_revisions_immutable_delete"); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "DELETE FROM article_revisions WHERE id = ?", id); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, deleteGuard); err != nil {
		return nil, err
	}
	return ids, tx.Commit()
}
