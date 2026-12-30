package content_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"hnamcms/internal/content"
)

func TestRedirectChainsAndCycles(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	for _, slug := range []string{"tin-cu", "tin-giua", "tin-moi", "khac"} {
		if err := store.CreateDraft(ctx, slug, "Tin", "Nội dung."); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(slug, want string) {
		t.Helper()
		got, err := store.ResolveRedirect(ctx, slug)
		if want == "" {
			if !errors.Is(err, content.ErrNotFound) {
				t.Fatalf("ResolveRedirect(%q) = %q, %v; want ErrNotFound", slug, got, err)
			}
			return
		}
		if err != nil || got != want {
			t.Fatalf("ResolveRedirect(%q) = %q, %v; want %q", slug, got, err, want)
		}
	}

	resolve("tin-cu", "")
	if err := store.SetRedirect(ctx, "tin-cu", "tin-giua"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetRedirect(ctx, "tin-giua", "tin-moi"); err != nil {
		t.Fatal(err)
	}
	// A redirect never points readers at an unpublished article.
	resolve("tin-cu", "")
	if err := store.Publish(ctx, "tin-moi"); err != nil {
		t.Fatal(err)
	}
	resolve("tin-cu", "tin-moi")
	resolve("tin-giua", "tin-moi")
	// The first published article on the chain is the destination.
	if err := store.Publish(ctx, "tin-giua"); err != nil {
		t.Fatal(err)
	}
	resolve("tin-cu", "tin-giua")

	for _, mapping := range [][2]string{{"tin-moi", "tin-moi"}, {"tin-moi", "tin-cu"}, {"tin-moi", "tin-giua"}, {"tin-giua", "tin-cu"}} {
		if err := store.SetRedirect(ctx, mapping[0], mapping[1]); !errors.Is(err, content.ErrRedirectCycle) || !errors.Is(err, content.ErrInvalid) {
			t.Errorf("SetRedirect(%q, %q) error = %v, want a rejected cycle", mapping[0], mapping[1], err)
		}
	}
	resolve("tin-moi", "")
	// Replacing a mapping is checked against the chain it creates.
	if err := store.SetRedirect(ctx, "tin-cu", "khac"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetRedirect(ctx, "khac", "tin-cu"); !errors.Is(err, content.ErrRedirectCycle) {
		t.Fatalf("two-step cycle error = %v", err)
	}
	if err := store.SetRedirect(ctx, "khac", "tin-moi"); err != nil {
		t.Fatal(err)
	}
	resolve("tin-cu", "tin-moi")

	if err := store.SetRedirect(ctx, "bai-da-xoa", "chua-co"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("redirect to a missing article error = %v", err)
	}
	for _, slug := range []string{"", "Tin-Cu", "a--b", "../tin-moi"} {
		if err := store.SetRedirect(ctx, slug, "tin-moi"); !errors.Is(err, content.ErrInvalid) {
			t.Errorf("SetRedirect(%q) error = %v", slug, err)
		}
		resolve(slug, "")
	}
	if err := store.DeleteRedirect(ctx, "tin-cu"); err != nil {
		t.Fatal(err)
	}
	resolve("tin-cu", "")
	if err := store.DeleteRedirect(ctx, "tin-cu"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("second delete error = %v", err)
	}
}

func TestResolveRedirectStopsOnStoredLoop(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// SetRedirect refuses loops, so write one directly as a damaged database would.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO article_redirects (old_slug, new_slug, created_at)
		VALUES ('mot', 'hai', 0), ('hai', 'ba', 0), ('ba', 'hai', 0)`); err != nil {
		t.Fatal(err)
	}
	if target, err := store.ResolveRedirect(ctx, "mot"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("ResolveRedirect on a stored loop = %q, %v", target, err)
	}
}
