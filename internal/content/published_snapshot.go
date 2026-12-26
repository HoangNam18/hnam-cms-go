package content

import (
	"context"
	"database/sql"
	"time"
)

// ReadPublishedSnapshot walks only published revisions from one read snapshot.
func ReadPublishedSnapshot(ctx context.Context, path string, consume func(Article) error) error {
	db, err := openReadOnly(path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
	SELECT a.slug, r.title, a.published_at, r.body, r.blocks
	FROM articles a JOIN article_revisions r ON r.id = a.published_revision_id
	ORDER BY a.published_at DESC, a.slug`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var article Article
		var publishedAt int64
		var raw *string
		if err := rows.Scan(&article.Slug, &article.Title, &publishedAt, &article.Body, &raw); err != nil {
			return err
		}
		article.PublishedAt = time.Unix(publishedAt, 0).UTC()
		article.Blocks, err = decodeBlocks(raw)
		if err != nil {
			return err
		}
		if err := consume(article); err != nil {
			return err
		}
	}
	return rows.Err()
}
