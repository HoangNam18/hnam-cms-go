package content

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

type ReviewNote struct {
	ID        int64  `json:"id"`
	Author    string `json:"author"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) ReviewNotes(ctx context.Context, slug string, revision int64) ([]ReviewNote, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT COALESCE(n.id, 0), COALESCE(u.username, ''),
		COALESCE(n.note, ''), COALESCE(n.created_at, 0)
		FROM articles a JOIN article_revisions r ON r.article_id = a.id
		LEFT JOIN revision_notes n ON n.revision_id = r.id LEFT JOIN users u ON u.id = n.author_id
		WHERE a.slug = ? AND r.id = ? ORDER BY n.id DESC LIMIT 100`, slug, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := make([]ReviewNote, 0)
	found := false
	for rows.Next() {
		found = true
		var note ReviewNote
		if err := rows.Scan(&note.ID, &note.Author, &note.Text, &note.CreatedAt); err != nil {
			return nil, err
		}
		if note.ID != 0 {
			notes = append(notes, note)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return notes, nil
}

func (s *Store) AddReviewNote(ctx context.Context, slug string, revision int64, token, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > 500 || strings.ContainsRune(text, 0) {
		return ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	author, err := userForSession(ctx, tx, token)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO revision_notes (revision_id, author_id, note, created_at)
		SELECT r.id, ?, ?, ? FROM articles a JOIN article_revisions r ON r.article_id = a.id
		WHERE a.slug = ? AND r.id = ?`, author.ID, text, time.Now().Unix(), slug, revision)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
