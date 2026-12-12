package content

import (
	"path/filepath"
	"testing"
	"time"
)

// TestPublishRevisionRetryKeepsSeededTimestampAndEventCount verifies that
// retrying publication of the already-published revision is a no-op. It
// seeds a known old published_at after the first publish so the assertion
// is deterministic without a clock field on Store.
func TestPublishRevisionRetryKeepsSeededTimestampAndEventCount(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	require := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	const (
		slug  = "bai-viet-dau-tien"
		title = "Bài viết đầu tiên"
		body  = "Dòng đầu & dòng tiếp theo."
	)
	require(store.CreateDraft(ctx, slug, title, body))

	history, err := store.GetHistory(ctx, slug)
	require(err)
	target := Publication{RevisionID: history.DraftRevisionID, LockVersion: history.LockVersion}
	require(store.PublishRevision(ctx, slug, target))

	// Seed a known old publication time, as if published long ago. A retry
	// that re-published would stamp it with the current time instead.
	const seededPublishedAt = int64(1_600_000_000) // 2020-09-13T12:26:40Z
	_, err = store.db.ExecContext(ctx, `UPDATE articles SET published_at = ? WHERE slug = ?`, seededPublishedAt, slug)
	require(err)

	eventCount := func() int {
		t.Helper()
		var events int
		err := store.db.QueryRowContext(ctx, `
			SELECT count(*) FROM publication_events e
			JOIN articles a ON a.id = e.article_id WHERE a.slug = ?`, slug).Scan(&events)
		require(err)
		return events
	}
	if events := eventCount(); events != 1 {
		t.Fatalf("want one publication event after first publish, got %d", events)
	}

	original, err := store.GetPublished(ctx, slug)
	require(err)
	if !original.PublishedAt.Equal(time.Unix(seededPublishedAt, 0).UTC()) {
		t.Fatalf("seeded published timestamp = %v, want %v", original.PublishedAt, time.Unix(seededPublishedAt, 0).UTC())
	}

	// Retry through both publication entry points, which share publish().
	require(store.PublishRevision(ctx, slug, target))
	require(store.Publish(ctx, slug))

	retry, err := store.GetPublished(ctx, slug)
	require(err)
	if retry != original {
		t.Fatalf("retry changed published article:\noriginal = %+v\nretry    = %+v", original, retry)
	}
	if !retry.PublishedAt.Equal(time.Unix(seededPublishedAt, 0).UTC()) {
		t.Fatalf("published timestamp after retry = %v, want seeded %v", retry.PublishedAt, time.Unix(seededPublishedAt, 0).UTC())
	}
	if retry.Slug != slug || retry.Title != title || retry.Body != body {
		t.Fatalf("article content incorrect after retry: %+v", retry)
	}
	if events := eventCount(); events != 1 {
		t.Fatalf("publication event count after retry = %d, want 1", events)
	}

	after, err := store.GetHistory(ctx, slug)
	require(err)
	if after.PublishedRevisionID == nil || *after.PublishedRevisionID != after.DraftRevisionID {
		t.Fatalf("published revision changed after retry: %+v", after)
	}
}
