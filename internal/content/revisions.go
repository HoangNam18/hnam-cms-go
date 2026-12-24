package content

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type Revision struct {
	Author          *string `json:"author"`
	Blocks          []Block `json:"blocks"`
	ID              int64   `json:"id"`
	Title           string  `json:"title"`
	Body            string  `json:"body"`
	CreatedAt       *int64  `json:"created_at"`
	MetaDescription *string `json:"meta_description,omitempty"`
}

type History struct {
	Featured            bool       `json:"featured,omitempty"`
	LockVersion         int64      `json:"lock_version"`
	DraftRevisionID     int64      `json:"draft_revision_id"`
	PublishedRevisionID *int64     `json:"published_revision_id"`
	Revisions           []Revision `json:"revisions"`
}

type Publication struct {
	RevisionID  int64
	LockVersion int64
}

func appendRevision(ctx context.Context, tx *sql.Tx, articleID int64, draft Draft, author *int64, isEdit bool) error {
	var blocks *string
	if draft.Blocks != nil {
		raw, err := json.Marshal(draft.Blocks)
		if err != nil {
			return err
		}
		str := string(raw)
		blocks = &str
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO article_revisions (article_id, title, body, created_at, author_id, blocks)
    VALUES (?, ?, ?, ?, ?, ?)`, articleID, draft.Title, draft.Body, time.Now().Unix(), author, blocks)
	if err != nil {
		return err
	}
	revisionID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if draft.MetaDescription != nil && *draft.MetaDescription != "" {
		_, err = tx.ExecContext(ctx, "INSERT INTO revision_descriptions (revision_id, description) VALUES (?, ?)", revisionID, *draft.MetaDescription)
	} else if draft.MetaDescription == nil && isEdit {
		_, err = tx.ExecContext(ctx, `INSERT INTO revision_descriptions (revision_id, description)
			SELECT ?, d.description FROM articles a JOIN revision_descriptions d ON d.revision_id = a.draft_revision_id WHERE a.id = ?`, revisionID, articleID)
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE articles SET draft_revision_id = ?, lock_version = lock_version + ? WHERE id = ?`,
		revisionID, isEdit, articleID)
	return err
}

func (s *Store) SaveDraft(ctx context.Context, slug, title, body string, version int64) error {
	return s.Edit(ctx, slug, Draft{Title: title, Body: body}, version, nil)
}

func (s *Store) Edit(ctx context.Context, slug string, draft Draft, version int64, author *int64) error {
	return editDraft(ctx, s, slug, draft, version, author)
}

type sqliteRevisionWriter struct{ tx *sql.Tx }

func (s *Store) WithRevisionTx(ctx context.Context, write func(RevisionWriter) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := write(sqliteRevisionWriter{tx}); err != nil {
		return err
	}
	return tx.Commit()
}

func (w sqliteRevisionWriter) AppendDraft(ctx context.Context, slug string, draft Draft, version int64, author *int64) error {
	var articleID, currentVersion int64
	err := w.tx.QueryRowContext(ctx, `SELECT id, lock_version FROM articles WHERE slug = ?`, slug).Scan(&articleID, &currentVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if currentVersion != version {
		return ErrConflict
	}
	return appendRevision(ctx, w.tx, articleID, draft, author, true)
}

func (s *Store) GetHistory(ctx context.Context, slug string) (History, error) {
	var history History
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.lock_version, a.draft_revision_id, a.published_revision_id, r.id, r.title, r.body, r.created_at, u.username, r.blocks,
			EXISTS(SELECT 1 FROM article_features f WHERE f.article_id = a.id), d.description
		FROM articles a JOIN article_revisions r ON r.article_id = a.id LEFT JOIN users u ON u.id=r.author_id
		LEFT JOIN revision_descriptions d ON d.revision_id = r.id WHERE a.slug = ? ORDER BY r.id DESC`, slug)
	if err != nil {
		return history, err
	}
	defer rows.Close()
	for rows.Next() {
		var revision Revision
		var raw *string
		if err := rows.Scan(&history.LockVersion, &history.DraftRevisionID, &history.PublishedRevisionID,
			&revision.ID, &revision.Title, &revision.Body, &revision.CreatedAt, &revision.Author, &raw, &history.Featured, &revision.MetaDescription); err != nil {
			return History{}, err
		}
		revision.Blocks, err = decodeBlocks(raw)
		if err != nil {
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
	id, err := publishInTransaction(ctx, tx, slug, target, actor, time.Now().Unix())
	if err != nil {
		return err
	}
	if err := cancelActive(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func publishInTransaction(ctx context.Context, tx *sql.Tx, slug string, target *Publication, actor *int64, now int64) (int64, error) {
	var articleID, draft, version int64
	var published *int64
	err := tx.QueryRowContext(ctx, `SELECT id, draft_revision_id, published_revision_id, lock_version FROM articles WHERE slug = ?`, slug).
		Scan(&articleID, &draft, &published, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if target != nil && (target.RevisionID != draft || target.LockVersion != version) {
		return 0, ErrConflict
	}
	if published != nil && *published == draft {
		return articleID, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE articles SET published_revision_id = ?, published_at = ? WHERE id = ?`,
		draft, now, articleID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO publication_events (article_id, revision_id, published_at, actor_id) VALUES (?, ?, ?, ?)`,
		articleID, draft, now, actor); err != nil {
		return 0, err
	}
	return articleID, nil
}

// UnpublishAs removes only the reviewed live revision, even when a newer draft exists.
func (s *Store) UnpublishAs(ctx context.Context, slug string, target Publication, session string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	user, err := userForSession(ctx, tx, session)
	if err != nil {
		return err
	}
	if user.Role != "publisher" && user.Role != "administrator" {
		return ErrForbidden
	}

	var id, version int64
	var live *int64
	var applied bool
	err = tx.QueryRowContext(ctx, `SELECT a.id, a.lock_version, a.published_revision_id,
        EXISTS (SELECT 1 FROM article_withdrawals w
                WHERE w.article_id=a.id AND w.lock_version=? AND w.revision_id=?)
        FROM articles a WHERE a.slug=?`, target.LockVersion, target.RevisionID, slug).
		Scan(&id, &version, &live, &applied)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if live == nil && applied && version-1 == target.LockVersion {
		return nil
	}
	if live == nil || *live != target.RevisionID || version != target.LockVersion {
		return ErrConflict
	}

	// Advance the lock so an earlier publish request cannot make the page live again.
	if _, err := tx.ExecContext(ctx, `UPDATE articles SET published_revision_id=NULL,
        published_at=NULL, lock_version=lock_version+1 WHERE id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO article_withdrawals
        (article_id, revision_id, lock_version, actor_id, withdrawn_at) VALUES (?, ?, ?, ?, ?)`,
		id, target.RevisionID, version, user.ID, time.Now().Unix()); err != nil {
		return err
	}
	if err := cancelActive(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
