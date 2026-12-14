package content

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Revision struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	CreatedAt *int64 `json:"created_at"`
}

type History struct {
	LockVersion         int64      `json:"lock_version"`
	DraftRevisionID     int64      `json:"draft_revision_id"`
	PublishedRevisionID *int64     `json:"published_revision_id"`
	Revisions           []Revision `json:"revisions"`
}

type Publication struct {
	RevisionID  int64
	LockVersion int64
}

func appendRevision(ctx context.Context, tx *sql.Tx, articleID int64, title, body string, isEdit bool) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO article_revisions (article_id, title, body, created_at)
		VALUES (?, ?, ?, ?)`, articleID, title, body, time.Now().Unix())
	if err != nil {
		return err
	}
	revisionID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE articles SET draft_revision_id = ?, lock_version = lock_version + ? WHERE id = ?`,
		revisionID, isEdit, articleID)
	return err
}

func (s *Store) SaveDraft(ctx context.Context, slug, title, body string, version int64) error {
	title, err := validateText(title, body)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var articleID, currentVersion int64
	err = tx.QueryRowContext(ctx, `SELECT id, lock_version FROM articles WHERE slug = ?`, slug).Scan(&articleID, &currentVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if currentVersion != version {
		return ErrConflict
	}
	if err := appendRevision(ctx, tx, articleID, title, body, true); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetHistory(ctx context.Context, slug string) (History, error) {
	var history History
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.lock_version, a.draft_revision_id, a.published_revision_id, r.id, r.title, r.body, r.created_at
		FROM articles a JOIN article_revisions r ON r.article_id = a.id WHERE a.slug = ? ORDER BY r.id DESC`, slug)
	if err != nil {
		return history, err
	}
	defer rows.Close()
	for rows.Next() {
		var revision Revision
		if err := rows.Scan(&history.LockVersion, &history.DraftRevisionID, &history.PublishedRevisionID,
			&revision.ID, &revision.Title, &revision.Body, &revision.CreatedAt); err != nil {
			return History{}, err
		}
		history.Revisions = append(history.Revisions, revision)
	}
	if err := rows.Err(); err != nil {
		return History{}, err
	}
	if len(history.Revisions) == 0 {
		return History{}, ErrNotFound
	}
	return history, nil
}

func (s *Store) PublishRevision(ctx context.Context, slug string, target Publication) error {
	return s.publish(ctx, slug, &target, nil)
}

func (s *Store) PublishAs(ctx context.Context, slug string, target Publication, session string) error {
	return s.publish(ctx, slug, &target, &session)
}

func (s *Store) publish(ctx context.Context, slug string, target *Publication, session *string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var actor *int64
	if session != nil {
		user, err := userForSession(ctx, tx, *session)
		if err != nil {
			return err
		}
		if user.Role != "publisher" && user.Role != "administrator" {
			return ErrForbidden
		}
		actor = &user.ID
	}
	var articleID, draft, version int64
	var published *int64
	err = tx.QueryRowContext(ctx, `SELECT id, draft_revision_id, published_revision_id, lock_version FROM articles WHERE slug = ?`, slug).
		Scan(&articleID, &draft, &published, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if target != nil && (target.RevisionID != draft || target.LockVersion != version) {
		return ErrConflict
	}
	if published != nil && *published == draft {
		return nil
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE articles SET published_revision_id = ?, published_at = ? WHERE id = ?`,
		draft, now, articleID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO publication_events (article_id, revision_id, published_at, actor_id) VALUES (?, ?, ?, ?)`,
		articleID, draft, now, actor); err != nil {
		return err
	}
	return tx.Commit()
}
