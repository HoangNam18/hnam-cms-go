package main

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"hnamcms/internal/content"
)

func TestTagCommand(t *testing.T) {
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.CreateDraft(ctx, "bai-viet", "Bài viết", "Nội dung."); err != nil {
		t.Fatal(err)
	}
	cms := func(args ...string) error {
		return run(ctx, append([]string{"-db", db, "tag"}, args...))
	}
	for _, tag := range [][2]string{{"go", "Go"}, {"sqlite", "SQLite"}} {
		if err := cms("create", "-slug", tag[0], "-name", tag[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := cms("set", "-article", "bai-viet", "-tags", "sqlite, go,"); err != nil {
		t.Fatal(err)
	}
	want := []content.Tag{{Slug: "go", Name: "Go"}, {Slug: "sqlite", Name: "SQLite"}}
	if got, err := store.ArticleTags(ctx, "bai-viet"); err != nil || !slices.Equal(got, want) {
		t.Fatalf("tags after the command = %v, %v", got, err)
	}
	if err := cms("set", "-article", "bai-viet", "-tags", "khong-co"); !errors.Is(err, content.ErrTagNotFound) {
		t.Fatalf("unknown tag error = %v", err)
	}
	if err := cms("set", "-article", "bai-viet", "-tags", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ArticleTags(ctx, "bai-viet"); err != nil || len(got) != 0 {
		t.Fatalf("tags after clearing = %v, %v", got, err)
	}
	if err := cms("rename"); err == nil {
		t.Fatal("unknown tag action accepted")
	}
	if err := cms("list", "extra"); err == nil {
		t.Fatal("positional argument accepted")
	}
}
