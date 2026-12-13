package content

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestRevisionsKeepThePublishedArticleUnchanged(t *testing.T) {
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
	const slug = "revision-demo"
	require(store.CreateDraft(ctx, slug, "First title", "First body"))
	require(store.Publish(ctx, slug))
	before, err := store.GetHistory(ctx, slug)
	require(err)
	require(store.SaveDraft(ctx, slug, "Second title", "Second body", before.LockVersion))
	if err := store.SaveDraft(ctx, slug, "Stale title", "Stale body", before.LockVersion); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale save returned %v", err)
	}
	if err := store.PublishRevision(ctx, slug, Publication{before.DraftRevisionID, before.LockVersion}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale publish returned %v", err)
	}
	live, err := store.GetPublished(ctx, slug)
	require(err)
	if live.Title != "First title" || live.Body != "First body" {
		t.Fatalf("live revision changed before publishing: %+v", live)
	}
	after, err := store.GetHistory(ctx, slug)
	require(err)
	if len(after.Revisions) != 2 || after.Revisions[0].Body != "Second body" || after.Revisions[1].Body != "First body" {
		t.Fatalf("unexpected history: %+v", after)
	}
	target := Publication{after.DraftRevisionID, after.LockVersion}
	require(store.PublishRevision(ctx, slug, target))
	require(store.PublishRevision(ctx, slug, target))
	live, err = store.GetPublished(ctx, slug)
	require(err)
	if live.Title != "Second title" || live.Body != "Second body" {
		t.Fatalf("unexpected live revision after publishing: %+v", live)
	}
	var events int
	require(store.db.QueryRowContext(ctx, "SELECT count(*) FROM publication_events").Scan(&events))
	if events != 2 {
		t.Fatalf("want two publication events, got %d", events)
	}
}
