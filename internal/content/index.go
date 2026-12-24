package content

import (
	"context"
	"strings"
	"time"
)

// ListPublishedIndex includes a short plain-text excerpt for each public card.
// The body is read through the published revision pointer. SQLite transfers
// only a short prefix to the server.
func (s *Store) ListPublishedIndex(ctx context.Context, limit, offset int) ([]ArticleSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.slug, r.title, a.published_at, substr(r.body, 1, 512)
		FROM articles a JOIN article_revisions r ON r.id = a.published_revision_id
		LEFT JOIN article_features f ON f.article_id = a.id
		WHERE a.published_revision_id IS NOT NULL
		ORDER BY (f.article_id IS NOT NULL) DESC, a.published_at DESC, a.slug LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []ArticleSummary
	for rows.Next() {
		var article ArticleSummary
		var publishedAt int64
		var body string
		if err := rows.Scan(&article.Slug, &article.Title, &publishedAt, &body); err != nil {
			return nil, err
		}
		article.PublishedAt = time.Unix(publishedAt, 0).UTC()
		article.Excerpt = excerpt(body)
		articles = append(articles, article)
	}
	return articles, rows.Err()
}

func excerpt(body string) string {
	text := []rune(strings.Join(strings.Fields(body), " "))
	if len(text) <= 160 {
		return string(text)
	}
	return strings.TrimSpace(string(text[:159])) + "…"
}
