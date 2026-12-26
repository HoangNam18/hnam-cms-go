package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

//go:embed translations.sql
var translationSchema string

// A BCP 47 style tag such as vi, en or pt-br, stored in lowercase.
var languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)

// Translation is one article in a translation group. Each article keeps its
// own slug, revisions and publication state.
type Translation struct {
	Slug      string `json:"slug"`
	Language  string `json:"language"`
	Published bool   `json:"published"`
}

// SetTranslation sets the language of an article. With an empty `of`, the
// article stays in its translation group or starts a new one. Otherwise it
// joins the group of the article `of`, which needs a language first. Only one
// article per language can be in a group. The articles' drafts, revisions,
// lock versions and publication state are not changed.
func (s *Store) SetTranslation(ctx context.Context, slug, language, of string) error {
	language = strings.ToLower(strings.TrimSpace(language))
	if len(language) > 35 || !languagePattern.MatchString(language) {
		return fmt.Errorf("%w: language must be a tag such as vi, en or pt-br", ErrInvalid)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var articleID int64
	var group *int64
	err = tx.QueryRowContext(ctx, `SELECT a.id, t.group_id FROM articles a
		LEFT JOIN article_translations t ON t.article_id = a.id WHERE a.slug = ?`, slug).Scan(&articleID, &group)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if of != "" && of != slug {
		var exists bool
		group = nil
		err = tx.QueryRowContext(ctx, `SELECT TRUE, t.group_id FROM articles a
			LEFT JOIN article_translations t ON t.article_id = a.id WHERE a.slug = ?`, of).Scan(&exists, &group)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if group == nil {
			return fmt.Errorf("%w: set the language of %s before linking a translation to it", ErrInvalid, of)
		}
	}
	if group == nil {
		result, err := tx.ExecContext(ctx, `INSERT INTO translation_groups DEFAULT VALUES`)
		if err != nil {
			return err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		group = &id
	}
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM article_translations
		WHERE group_id = ? AND language = ? AND article_id <> ?)`, *group, language, articleID).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%w: the translation group already has a %s article", ErrDuplicate, language)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO article_translations (article_id, group_id, language) VALUES (?, ?, ?)
		ON CONFLICT (article_id) DO UPDATE SET group_id = excluded.group_id, language = excluded.language`,
		articleID, *group, language); err != nil {
		return err
	}
	return tx.Commit()
}

// RemoveTranslation takes an article out of its translation group. The other
// articles stay linked to each other.
func (s *Store) RemoveTranslation(ctx context.Context, slug string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var articleID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM articles WHERE slug = ?`, slug).Scan(&articleID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM article_translations WHERE article_id = ?`, articleID); err != nil {
		return err
	}
	return tx.Commit()
}

// Translations returns every article in the translation group of slug,
// including the article itself, ordered by language. An article without a
// language returns an empty list.
func (s *Store) Translations(ctx context.Context, slug string) ([]Translation, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT member.slug, t.language, member.published_revision_id IS NOT NULL
		FROM articles a
		LEFT JOIN article_translations own ON own.article_id = a.id
		LEFT JOIN article_translations t ON t.group_id = own.group_id
		LEFT JOIN articles member ON member.id = t.article_id
		WHERE a.slug = ? ORDER BY t.language`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	found := false
	translations := []Translation{}
	for rows.Next() {
		found = true
		var member, language *string
		var published *bool
		if err := rows.Scan(&member, &language, &published); err != nil {
			return nil, err
		}
		if member != nil {
			translations = append(translations, Translation{Slug: *member, Language: *language, Published: *published})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return translations, nil
}
