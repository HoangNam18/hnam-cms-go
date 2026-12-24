package content

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"unicode/utf8"
)

const maxSnapshotBytes = 64 << 20

type importArticle struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Draft       int64  `json:"draft_revision_id"`
	Published   *int64 `json:"published_revision_id"`
	PublishedAt *int64 `json:"published_at"`
	Version     int64  `json:"lock_version"`
}

type importRevision struct {
	ID        int64           `json:"id"`
	Article   int64           `json:"article_id"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	CreatedAt *int64          `json:"created_at"`
	Blocks    json.RawMessage `json:"blocks"`
}

type importEvent struct {
	ID          int64  `json:"id"`
	Article     int64  `json:"article_id"`
	Revision    int64  `json:"revision_id"`
	PublishedAt *int64 `json:"published_at"`
}

type importWithdrawal struct {
	Article     int64  `json:"article_id"`
	Revision    int64  `json:"revision_id"`
	Version     int64  `json:"lock_version"`
	WithdrawnAt *int64 `json:"withdrawn_at"`
}

type contentSnapshot struct {
	Version     int                `json:"format_version"`
	Articles    []importArticle    `json:"articles"`
	Revisions   []importRevision   `json:"revisions"`
	Events      []importEvent      `json:"publication_events"`
	Withdrawals []importWithdrawal `json:"withdrawals"`
}

type ImportReport struct {
	DryRun      bool `json:"dry_run"`
	Articles    int  `json:"articles"`
	Revisions   int  `json:"revisions"`
	Events      int  `json:"publication_events"`
	Withdrawals int  `json:"withdrawals"`
}

func readSnapshot(file string) (contentSnapshot, error) {
	var snapshot contentSnapshot
	input, err := os.Open(file)
	if err != nil {
		return snapshot, err
	}
	defer input.Close()
	raw, err := io.ReadAll(io.LimitReader(input, maxSnapshotBytes+1))
	if err != nil {
		return snapshot, err
	}
	if len(raw) > maxSnapshotBytes || !utf8.Valid(raw) {
		return snapshot, errors.New("snapshot must be at most 64 MiB of UTF-8 JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return snapshot, fmt.Errorf("decode snapshot: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return snapshot, errors.New("snapshot must contain a single JSON document")
	}
	return snapshot, snapshot.validate()
}

func (s contentSnapshot) validate() error {
	if s.Version != 1 || s.Articles == nil || s.Revisions == nil || s.Events == nil || s.Withdrawals == nil {
		return errors.New("expected content snapshot format version 1 with all four arrays")
	}
	articles, slugs := map[int64]int64{}, map[string]bool{}
	for _, item := range s.Articles {
		if item.ID <= 0 || item.Version <= 0 || articles[item.ID] != 0 || slugs[item.Slug] || !validSlug(item.Slug) ||
			(item.Published == nil) != (item.PublishedAt == nil) {
			return fmt.Errorf("invalid or duplicate snapshot article %q", item.Slug)
		}
		articles[item.ID], slugs[item.Slug] = item.Version, true
	}

	revisions := map[int64]int64{}
	for _, entry := range s.Revisions {
		if entry.ID <= 0 || revisions[entry.ID] != 0 || articles[entry.Article] == 0 {
			return fmt.Errorf("invalid or duplicate snapshot revision %d", entry.ID)
		}
		draft := Draft{Title: entry.Title, Body: entry.Body}
		decoder := json.NewDecoder(bytes.NewReader(entry.Blocks))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&draft.Blocks) != nil || draft.validate() != nil {
			return fmt.Errorf("invalid content for snapshot revision %d", entry.ID)
		}
		revisions[entry.ID] = entry.Article
	}
	for _, item := range s.Articles {
		if revisions[item.Draft] != item.ID || (item.Published != nil && revisions[*item.Published] != item.ID) {
			return fmt.Errorf("invalid revision pointers for %q", item.Slug)
		}
	}
	events := map[int64]bool{}
	for _, event := range s.Events {
		if event.ID <= 0 || events[event.ID] || event.Article <= 0 || revisions[event.Revision] != event.Article || event.PublishedAt == nil {
			return fmt.Errorf("invalid or duplicate publication event %d", event.ID)
		}
		events[event.ID] = true
	}
	withdrawals := map[[2]int64]bool{}
	for _, event := range s.Withdrawals {
		key := [2]int64{event.Article, event.Version}
		if event.Version <= 0 || event.Version > articles[event.Article] || revisions[event.Revision] != event.Article || withdrawals[key] || event.WithdrawnAt == nil {
			return fmt.Errorf("invalid or duplicate withdrawal for snapshot article %d", event.Article)
		}
		withdrawals[key] = true
	}
	return nil
}

type importIDs struct {
	Article  int64
	Revision int64
	Event    int64
	Actor    int64
}

func (s contentSnapshot) inspect(ctx context.Context, tx *sql.Tx, actor string) (importIDs, error) {
	var ids importIDs
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return ids, err
	}
	if version != schemaVersion {
		return ids, fmt.Errorf("import-json requires SQLite schema version %d, found %d", schemaVersion, version)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT MAX(id) FROM articles), 0),
		COALESCE((SELECT MAX(id) FROM article_revisions), 0), COALESCE((SELECT MAX(id) FROM publication_events), 0)`).
		Scan(&ids.Article, &ids.Revision, &ids.Event); err != nil {
		return ids, err
	}
	ids.Article, ids.Revision, ids.Event = max(0, ids.Article), max(0, ids.Revision), max(0, ids.Event)
	for _, item := range s.Articles {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM articles WHERE slug = ?)", item.Slug).Scan(&exists); err != nil {
			return ids, err
		}
		if exists {
			return ids, fmt.Errorf("article slug already exists: %s", item.Slug)
		}
		if item.ID > math.MaxInt64-ids.Article {
			return ids, errors.New("article ID range exhausted")
		}
	}
	for _, item := range s.Revisions {
		if item.ID > math.MaxInt64-ids.Revision {
			return ids, errors.New("revision ID range exhausted")
		}
	}
	for _, item := range s.Events {
		if item.ID > math.MaxInt64-ids.Event {
			return ids, errors.New("publication event ID range exhausted")
		}
	}
	if len(s.Withdrawals) != 0 {
		err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE username = ? AND role = 'administrator' AND disabled = 0", actor).Scan(&ids.Actor)
		if errors.Is(err, sql.ErrNoRows) {
			return ids, errors.New("snapshot withdrawals require --withdrawal-actor naming an active administrator")
		}
		if err != nil {
			return ids, err
		}
	}
	return ids, nil
}

func (s contentSnapshot) apply(ctx context.Context, tx *sql.Tx, ids importIDs) error {
	for _, item := range s.Articles {
		if _, err := tx.ExecContext(ctx, "INSERT INTO articles(id, slug, lock_version) VALUES (?, ?, ?)", item.ID+ids.Article, item.Slug, item.Version); err != nil {
			return err
		}
	}
	for _, entry := range s.Revisions {
		var blocks any
		if string(entry.Blocks) != "null" {
			blocks = string(entry.Blocks)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO article_revisions(id, article_id, title, body, created_at, blocks)
			VALUES (?, ?, ?, ?, ?, ?)`, entry.ID+ids.Revision, entry.Article+ids.Article, entry.Title, entry.Body, entry.CreatedAt, blocks); err != nil {
			return err
		}
	}
	for _, item := range s.Articles {
		var published any
		if item.Published != nil {
			published = *item.Published + ids.Revision
		}
		if _, err := tx.ExecContext(ctx, `UPDATE articles SET draft_revision_id = ?, published_revision_id = ?, published_at = ?
			WHERE id = ?`, item.Draft+ids.Revision, published, item.PublishedAt, item.ID+ids.Article); err != nil {
			return err
		}
	}
	for _, event := range s.Events {
		if _, err := tx.ExecContext(ctx, `INSERT INTO publication_events(id, article_id, revision_id, published_at)
			VALUES (?, ?, ?, ?)`, event.ID+ids.Event, event.Article+ids.Article, event.Revision+ids.Revision, event.PublishedAt); err != nil {
			return err
		}
	}
	for _, event := range s.Withdrawals {
		if _, err := tx.ExecContext(ctx, `INSERT INTO article_withdrawals(article_id, revision_id, lock_version, actor_id, withdrawn_at)
			VALUES (?, ?, ?, ?, ?)`, event.Article+ids.Article, event.Revision+ids.Revision, event.Version, ids.Actor, event.WithdrawnAt); err != nil {
			return err
		}
	}
	return nil
}

// ImportJSON validates a portable content snapshot before opening SQLite for writes.
func ImportJSON(ctx context.Context, path, file, actor string, dryRun bool) (ImportReport, error) {
	if path == "" || file == "" {
		return ImportReport{}, errors.New("database path and --file are required")
	}
	snapshot, err := readSnapshot(file)
	if err != nil {
		return ImportReport{}, err
	}
	report := ImportReport{dryRun, len(snapshot.Articles), len(snapshot.Revisions), len(snapshot.Events), len(snapshot.Withdrawals)}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if len(snapshot.Withdrawals) != 0 {
			return report, errors.New("create an active administrator in the target database before importing withdrawals")
		}
		if dryRun {
			return report, nil
		}
	} else if err != nil {
		return report, err
	} else if err := inspectImport(ctx, path, snapshot, actor); err != nil || dryRun {
		return report, err
	}

	store, err := Open(ctx, path)
	if err != nil {
		return report, err
	}
	defer store.Close()
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	ids, err := snapshot.inspect(ctx, tx, actor)
	if err != nil {
		return report, err
	}
	if err := snapshot.apply(ctx, tx, ids); err != nil {
		return report, err
	}
	return report, tx.Commit()
}

func inspectImport(ctx context.Context, path string, snapshot contentSnapshot, actor string) error {
	db, err := openReadOnly(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = snapshot.inspect(ctx, tx, actor)
	return err
}
