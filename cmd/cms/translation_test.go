package main

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"hnamcms/internal/content"
)

func TestTranslationCommand(t *testing.T) {
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	for _, slug := range []string{"chao-mung", "welcome"} {
		if err := store.CreateDraft(ctx, slug, "Tiêu đề", "Nội dung."); err != nil {
			t.Fatal(err)
		}
	}
	cms := func(args ...string) error {
		return run(ctx, append([]string{"-db", db, "translation"}, args...))
	}
	if err := cms("-slug", "chao-mung", "-language", "vi"); err != nil {
		t.Fatal(err)
	}
	if err := cms("-slug", "welcome", "-language", "en", "-of", "chao-mung"); err != nil {
		t.Fatal(err)
	}
	want := []content.Translation{{Slug: "welcome", Language: "en"}, {Slug: "chao-mung", Language: "vi"}}
	if got, err := store.Translations(ctx, "chao-mung"); err != nil || !slices.Equal(got, want) {
		t.Fatalf("group after the command = %v, %v", got, err)
	}
	if err := cms("-slug", "welcome"); err != nil {
		t.Fatalf("listing the group: %v", err)
	}
	if err := cms("-slug", "welcome", "-of", "chao-mung"); err == nil {
		t.Fatal("-of without -language accepted")
	}
	if err := cms("-slug", "welcome", "-remove", "-language", "en"); err == nil {
		t.Fatal("-remove with -language accepted")
	}
	if err := cms("-slug", "welcome", "-remove"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Translations(ctx, "chao-mung"); err != nil || !slices.Equal(got, want[1:]) {
		t.Fatalf("group after removal = %v, %v", got, err)
	}
	if err := cms("-slug", "khong-co"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("missing article error = %v", err)
	}
}
