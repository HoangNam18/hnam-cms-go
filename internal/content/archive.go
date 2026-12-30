package content

import (
	"context"
	"time"
)

// ListPublishedBetween returns public articles in the half-open UTC interval.
func (s *Store) ListPublishedBetween(ctx context.Context, start, end time.Time) ([]ArticleSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.slug, r.title, a.published_at
		FROM articles a JOIN article_revisions r ON r.id = a.published_revision_id
		WHERE a.published_revision_id IS NOT NULL AND a.published_at >= ? AND a.published_at < ?
		ORDER BY a.published_at DESC, a.slug`, start.Unix(), end.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []ArticleSummary
	for rows.Next() {
		var article ArticleSummary
		var publishedAt int64
		if err := rows.Scan(&article.Slug, &article.Title, &publishedAt); err != nil {
			return nil, err
		}
		article.PublishedAt = time.Unix(publishedAt, 0).UTC()
		articles = append(articles, article)
	}
	return articles, rows.Err()
}
