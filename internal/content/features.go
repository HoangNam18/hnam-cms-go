package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
)

//go:embed editorial_features.sql
var editorialFeatures string

func (s *Store) SetFeatured(ctx context.Context, slug, token string, featured bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	user, err := userForSession(ctx, tx, token)
	if err != nil {
		return err
	}
	if user.Role != "publisher" && user.Role != "administrator" {
		return ErrForbidden
	}
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM articles WHERE slug = ?", slug).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	statement := "DELETE FROM article_features WHERE article_id = ?"
	if featured {
		statement = "INSERT INTO article_features (article_id) VALUES (?) ON CONFLICT DO NOTHING"
	}
	if _, err := tx.ExecContext(ctx, statement, id); err != nil {
		return err
	}
	return tx.Commit()
}
