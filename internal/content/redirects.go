package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"
)

//go:embed redirects.sql
var redirectSchema string

var ErrRedirectCycle = fmt.Errorf("%w: redirect would form a cycle", ErrInvalid)

func validSlug(slug string) bool {
	return len(slug) <= 120 && slugPattern.MatchString(slug)
}

// SetRedirect maps the public path of oldSlug to the article at newSlug,
// replacing any earlier mapping for oldSlug. The target article must exist.
// A mapping that would lead back to oldSlug, directly or through other
// redirects, returns ErrRedirectCycle.
func (s *Store) SetRedirect(ctx context.Context, oldSlug, newSlug string) error {
	if !validSlug(oldSlug) || !validSlug(newSlug) {
		return fmt.Errorf("%w: redirect slugs must be valid article slugs", ErrInvalid)
	}
	if oldSlug == newSlug {
		return ErrRedirectCycle
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM articles WHERE slug = ?)`, newSlug).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	// Follow the chain that starts at the new target. Reaching the old slug
	// means the new mapping would close a loop. UNION stops on any repeated
	// slug, so the walk ends even if the stored chain was edited by hand.
	var loops bool
	err = tx.QueryRowContext(ctx, `
		WITH RECURSIVE chain (slug) AS (
			SELECT ?1
			UNION
			SELECT r.new_slug FROM chain JOIN article_redirects r ON r.old_slug = chain.slug
		)
		SELECT EXISTS (SELECT 1 FROM chain WHERE slug = ?2)`, newSlug, oldSlug).Scan(&loops)
	if err != nil {
		return err
	}
	if loops {
		return ErrRedirectCycle
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO article_redirects (old_slug, new_slug, created_at) VALUES (?, ?, ?)
		ON CONFLICT (old_slug) DO UPDATE SET new_slug = excluded.new_slug, created_at = excluded.created_at`,
		oldSlug, newSlug, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteRedirect(ctx context.Context, oldSlug string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM article_redirects WHERE old_slug = ?`, oldSlug)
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
	return nil
}

// ResolveRedirect follows the redirects from slug and returns the first
// published article on the way. A missing mapping, a chain that only reaches
// unpublished articles and a loop all return ErrNotFound, so a
// redirect never reveals a draft's slug.
func (s *Store) ResolveRedirect(ctx context.Context, slug string) (string, error) {
	if !validSlug(slug) {
		return "", ErrNotFound
	}
	var target string
	// Each slug has at most one mapping and the walk stops at the first
	// published article, so at most one row is live.
	err := s.db.QueryRowContext(ctx, `
		WITH RECURSIVE chain (slug, live) AS (
			SELECT ?, FALSE
			UNION
			SELECT r.new_slug, a.published_revision_id IS NOT NULL FROM chain
			JOIN article_redirects r ON r.old_slug = chain.slug
			LEFT JOIN articles a ON a.slug = r.new_slug
			WHERE NOT chain.live
		)
		SELECT slug FROM chain WHERE live`, slug).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return target, err
}
