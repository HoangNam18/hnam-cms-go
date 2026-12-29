package main

import (
	"errors"
	"path/filepath"
	"testing"

	"hnamcms/internal/content"
)

func TestRedirectCommand(t *testing.T) {
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.CreateDraft(ctx, "bai-moi", "Bài mới", "Nội dung."); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "bai-moi"); err != nil {
		t.Fatal(err)
	}

	if err := run(ctx, []string{"-db", db, "redirect", "-from", "bai-cu", "-to", "bai-moi"}); err != nil {
		t.Fatal(err)
	}
	if target, err := store.ResolveRedirect(ctx, "bai-cu"); err != nil || target != "bai-moi" {
		t.Fatalf("redirect after the command = %q, %v", target, err)
	}
	if err := run(ctx, []string{"-db", db, "redirect", "-from", "bai-moi", "-to", "bai-moi"}); !errors.Is(err, content.ErrRedirectCycle) {
		t.Fatalf("self redirect error = %v", err)
	}
	if err := run(ctx, []string{"-db", db, "redirect", "-from", "bai-cu", "-to", "bai-moi", "-delete"}); err == nil {
		t.Fatal("-delete accepted -to")
	}
	if err := run(ctx, []string{"-db", db, "redirect", "-from", "bai-cu", "-delete"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ResolveRedirect(ctx, "bai-cu"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("redirect after deletion error = %v", err)
	}
}
