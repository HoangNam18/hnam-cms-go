package content_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"hnamcms/internal/content"
)

func TestArticleTags(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	for slug, name := range map[string]string{"go": "Go", "sqlite": "SQLite", "ha-noi": " Hà Nội "} {
		if err := store.CreateTag(ctx, slug, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreateTag(ctx, "go", "Golang"); !errors.Is(err, content.ErrDuplicate) {
		t.Fatalf("duplicate tag error = %v", err)
	}
	for _, input := range [][2]string{{"Go", "Go"}, {"a--b", "A"}, {"rong", " "}, {"dai", strings.Repeat("é", 101)}, {"dieu-khien", "a\nb"}} {
		if err := store.CreateTag(ctx, input[0], input[1]); !errors.Is(err, content.ErrInvalid) {
			t.Errorf("CreateTag(%q, %q) error = %v", input[0], input[1], err)
		}
	}
	tags, err := store.ListTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []content.Tag{{Slug: "go", Name: "Go"}, {Slug: "ha-noi", Name: "Hà Nội"}, {Slug: "sqlite", Name: "SQLite"}}
	if !slices.Equal(tags, want) {
		t.Fatalf("ListTags = %v, want %v", tags, want)
	}

	if err := store.CreateDraft(ctx, "bai-viet", "Bài viết", "Nội dung."); err != nil {
		t.Fatal(err)
	}
	if err := store.SetArticleTags(ctx, "bai-viet", []string{"sqlite", "go", "ha-noi", "go"}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ArticleTags(ctx, "bai-viet"); err != nil || !slices.Equal(got, want) {
		t.Fatalf("ArticleTags = %v, %v; want %v", got, err, want)
	}
	// A failed replacement keeps the previous tags.
	if err := store.SetArticleTags(ctx, "bai-viet", []string{"go", "khong-co"}); !errors.Is(err, content.ErrTagNotFound) {
		t.Fatalf("unknown tag error = %v", err)
	}
	if got, _ := store.ArticleTags(ctx, "bai-viet"); len(got) != 3 {
		t.Fatalf("tags after a failed replacement = %v", got)
	}
	if err := store.SetArticleTags(ctx, "bai-viet", []string{"go"}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ArticleTags(ctx, "bai-viet"); err != nil || !slices.Equal(got, want[:1]) {
		t.Fatalf("ArticleTags after replacing = %v, %v", got, err)
	}
	if err := store.SetArticleTags(ctx, "bai-viet", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ArticleTags(ctx, "bai-viet"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ArticleTags after clearing = %#v, %v", got, err)
	}
	if err := store.SetArticleTags(ctx, "khong-co", []string{"go"}); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("tagging a missing article error = %v", err)
	}
	if _, err := store.ArticleTags(ctx, "khong-co"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("tags of a missing article error = %v", err)
	}
	many := make([]string, content.MaxArticleTags+1)
	for i := range many {
		many[i] = fmt.Sprintf("the-%d", i)
	}
	if err := store.SetArticleTags(ctx, "bai-viet", many); !errors.Is(err, content.ErrInvalid) {
		t.Fatalf("too many tags error = %v", err)
	}
}

func TestTagListingReturnsOnlyPublishedArticles(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	for _, tag := range []string{"go", "sqlite"} {
		if err := store.CreateTag(ctx, tag, strings.ToUpper(tag)); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"cong-khai", "ban-nhap", "khong-the"} {
		if err := store.CreateDraft(ctx, slug, "Bài "+slug, "Nội dung."); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetArticleTags(ctx, "cong-khai", []string{"go", "sqlite"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetArticleTags(ctx, "ban-nhap", []string{"go"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "cong-khai"); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "khong-the"); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"go", "sqlite"} {
		got, articles, err := store.ListPublishedByTag(ctx, tag)
		if err != nil {
			t.Fatal(err)
		}
		if got.Slug != tag || len(articles) != 1 || articles[0].Slug != "cong-khai" || articles[0].Title != "Bài cong-khai" {
			t.Fatalf("ListPublishedByTag(%q) = %+v, %+v", tag, got, articles)
		}
	}
	// Editing a tagged article keeps the published title in the listing.
	history, err := store.GetHistory(ctx, "cong-khai")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDraft(ctx, "cong-khai", "Tiêu đề nháp", "Bản sửa.", history.LockVersion); err != nil {
		t.Fatal(err)
	}
	if _, articles, err := store.ListPublishedByTag(ctx, "go"); err != nil || len(articles) != 1 || articles[0].Title != "Bài cong-khai" {
		t.Fatalf("listing after a draft edit = %+v, %v", articles, err)
	}
	// A withdrawn article leaves the listing too.
	const password = "sample password for tests"
	if err := store.CreateUser(ctx, "reviewer", "publisher", []byte(password)); err != nil {
		t.Fatal(err)
	}
	_, session, err := store.Login(ctx, "reviewer", password, "")
	if err != nil {
		t.Fatal(err)
	}
	if history, err = store.GetHistory(ctx, "cong-khai"); err != nil {
		t.Fatal(err)
	}
	live := content.Publication{RevisionID: *history.PublishedRevisionID, LockVersion: history.LockVersion}
	if err := store.UnpublishAs(ctx, "cong-khai", live, session); err != nil {
		t.Fatal(err)
	}
	if _, articles, err := store.ListPublishedByTag(ctx, "go"); err != nil || len(articles) != 0 {
		t.Fatalf("listing after withdrawal = %+v, %v", articles, err)
	}
	if _, _, err := store.ListPublishedByTag(ctx, "khong-co"); !errors.Is(err, content.ErrTagNotFound) {
		t.Fatalf("unknown tag error = %v", err)
	}
}
