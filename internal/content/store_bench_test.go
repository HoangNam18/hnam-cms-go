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

			tx, err := store.db.BeginTx(ctx, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer tx.Rollback()
			insert, err := tx.PrepareContext(ctx, `
				INSERT INTO articles (slug, title, body, published_at) VALUES (?, ?, ?, ?)
			`)
			if err != nil {
				b.Fatal(err)
			}
			defer insert.Close()
			for i := range size {
				var publishedAt any
				if i%2 == 0 {
					// Pairs share a timestamp so the fixture also uses the slug ordering.
					publishedAt = int64(1_700_000_000 + i/4)
				}
				if _, err := insert.ExecContext(ctx, fmt.Sprintf("article-%05d", i), "Article", "Example content", publishedAt); err != nil {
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
