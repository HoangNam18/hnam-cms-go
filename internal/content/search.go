package content

import (
	"context"
	_ "embed"
	"time"
)

//go:embed search.sql
var searchPublishedQuery string

// SearchPublished returns the latest published revisions containing the term.
func (s *Store) SearchPublished(ctx context.Context, term string) ([]ArticleSummary, error) {
	rows, err := s.db.QueryContext(ctx, searchPublishedQuery, term)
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
