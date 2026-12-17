package content

import (
	"fmt"
	"path/filepath"
	"testing"
)

func BenchmarkListPublished(b *testing.B) {
	for _, size := range []int{100, 10_000} {
		b.Run(fmt.Sprintf("articles=%d", size), func(b *testing.B) {
			ctx := b.Context()
			store, err := Open(ctx, filepath.Join(b.TempDir(), "bench.db"))
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				if err := store.Close(); err != nil {
					b.Error(err)
				}
			})

			for i := range size {
				slug := fmt.Sprintf("article-%05d", i)
				if err := store.CreateDraft(ctx, slug, "Article", "Example content"); err != nil {
					b.Fatal(err)
				}
				if i%2 == 0 {
					if err := store.Publish(ctx, slug); err != nil {
						b.Fatal(err)
					}
				}
			}

			// The public write operations keep the fixture compatible across
			// schemas. Normalize only publication times so each pair is tied.
			tx, err := store.db.BeginTx(ctx, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer tx.Rollback()
			update, err := tx.PrepareContext(ctx, "UPDATE articles SET published_at = ? WHERE slug = ?")
			if err != nil {
				b.Fatal(err)
			}
			defer update.Close()
			for i := 0; i < size; i += 2 {
				publishedAt := int64(1_700_000_000 + i/4)
				if _, err := update.ExecContext(ctx, publishedAt, fmt.Sprintf("article-%05d", i)); err != nil {
					b.Fatal(err)
				}
			}
			if err := tx.Commit(); err != nil {
				b.Fatal(err)
			}

			// Check the mix and warm the connection before the timed query loop.
			articles, err := store.ListPublished(ctx)
			if err != nil {
				b.Fatal(err)
			}
			if got, want := len(articles), size/2; got != want {
				b.Fatalf("published fixtures = %d; want %d", got, want)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := store.ListPublished(ctx); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
