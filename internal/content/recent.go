package content

import (
	"context"
	_ "embed"
	"time"
)

//go:embed recent.sql
var recentQuery string

// RecentPublished reads only the newest public entries for a feed.
func (s *Store) RecentPublished(ctx context.Context) ([]ArticleSummary, error) {
	rows, err := s.db.QueryContext(ctx, recentQuery)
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
