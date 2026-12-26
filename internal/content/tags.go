package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed tags.sql
var tagSchema string

// MaxArticleTags limits how many tags one article can carry.
const MaxArticleTags = 50

var ErrTagNotFound = errors.New("tag not found")

type Tag struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func (s *Store) CreateTag(ctx context.Context, slug, name string) error {
	if len(slug) > 120 || !slugPattern.MatchString(slug) {
		return fmt.Errorf("%w: tag slug must be 1 to 120 characters using lowercase ASCII letters, digits, and single hyphens between words", ErrInvalid)
	}
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("%w: tag name must contain 1 to 100 UTF-8 characters", ErrInvalid)
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO tags (slug, name) VALUES (?, ?) ON CONFLICT (slug) DO NOTHING`, slug, name)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("%w: tag %s already exists", ErrDuplicate, slug)
	}
	return nil
}

func (s *Store) ListTags(ctx context.Context) ([]Tag, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, name FROM tags ORDER BY slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []Tag{}
	for rows.Next() {
		var tag Tag
		if err := rows.Scan(&tag.Slug, &tag.Name); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

// SetArticleTags replaces the tags of an article. It changes neither the
// draft nor the published revision. Published articles appear in the new
// tag listings right away.
func (s *Store) SetArticleTags(ctx context.Context, articleSlug string, tagSlugs []string) error {
	unique := make(map[string]bool, len(tagSlugs))
	for _, slug := range tagSlugs {
		unique[slug] = true
	}
	if len(unique) > MaxArticleTags {
		return fmt.Errorf("%w: an article can have at most %d tags", ErrInvalid, MaxArticleTags)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var articleID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM articles WHERE slug = ?`, articleSlug).Scan(&articleID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM article_tags WHERE article_id = ?`, articleID); err != nil {
		return err
	}
	for slug := range unique {
		result, err := tx.ExecContext(ctx, `INSERT INTO article_tags (article_id, tag_id)
			SELECT ?, id FROM tags WHERE slug = ?`, articleID, slug)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("%w: %s", ErrTagNotFound, slug)
		}
	}
	return tx.Commit()
}

// ArticleTags returns the tags of any article, published or not.
func (s *Store) ArticleTags(ctx context.Context, articleSlug string) ([]Tag, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.slug, t.name FROM articles a
		LEFT JOIN article_tags at ON at.article_id = a.id LEFT JOIN tags t ON t.id = at.tag_id
		WHERE a.slug = ? ORDER BY t.slug`, articleSlug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := false
	tags := []Tag{}
	for rows.Next() {
		found = true
		var slug, name *string
		if err := rows.Scan(&slug, &name); err != nil {
			return nil, err
		}
		if slug != nil {
			tags = append(tags, Tag{Slug: *slug, Name: *name})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return tags, nil
}

// ListPublishedByTag returns the tag and its published articles in the same
// order as the public index. Drafts and withdrawn articles are left out.
func (s *Store) ListPublishedByTag(ctx context.Context, tagSlug string) (Tag, []ArticleSummary, error) {
	tag := Tag{Slug: tagSlug}
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id, name FROM tags WHERE slug = ?`, tagSlug).Scan(&id, &tag.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return Tag{}, nil, ErrTagNotFound
	}
	if err != nil {
		return Tag{}, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.slug, r.title, a.published_at
		FROM article_tags at
		JOIN articles a ON a.id = at.article_id
		JOIN article_revisions r ON r.id = a.published_revision_id
		WHERE at.tag_id = ? ORDER BY a.published_at DESC, a.slug`, id)
	if err != nil {
		return Tag{}, nil, err
	}
	defer rows.Close()
	var articles []ArticleSummary
	for rows.Next() {
		var article ArticleSummary
		var publishedAt int64
		if err := rows.Scan(&article.Slug, &article.Title, &publishedAt); err != nil {
			return Tag{}, nil, err
		}
		article.PublishedAt = time.Unix(publishedAt, 0).UTC()
		articles = append(articles, article)
	}
	if err := rows.Err(); err != nil {
		return Tag{}, nil, err
	}
	return tag, articles, nil
}
