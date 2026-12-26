package content_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"hnamcms/internal/content"
)

func TestTranslationsKeepIndependentEditorialState(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	if err := store.CreateDraft(ctx, "chao-mung", "Chào mừng", "Nội dung tiếng Việt."); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateDraft(ctx, "welcome", "Welcome", "English text."); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "chao-mung"); err != nil {
		t.Fatal(err)
	}
	before := map[string]content.History{}
	for _, slug := range []string{"chao-mung", "welcome"} {
		history, err := store.GetHistory(ctx, slug)
		if err != nil {
			t.Fatal(err)
		}
		before[slug] = history
	}

	if err := store.SetTranslation(ctx, "chao-mung", " VI ", ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTranslation(ctx, "welcome", "en", "chao-mung"); err != nil {
		t.Fatal(err)
	}
	group := []content.Translation{{Slug: "welcome", Language: "en"}, {Slug: "chao-mung", Language: "vi", Published: true}}
	for _, slug := range []string{"chao-mung", "welcome"} {
		got, err := store.Translations(ctx, slug)
		if err != nil || !slices.Equal(got, group) {
			t.Fatalf("Translations(%q) = %v, %v; want %v", slug, got, err, group)
		}
		// Linking leaves revisions, lock versions and publication untouched.
		history, err := store.GetHistory(ctx, slug)
		if err != nil {
			t.Fatal(err)
		}
		old := before[slug]
		if history.LockVersion != old.LockVersion || history.DraftRevisionID != old.DraftRevisionID ||
			(history.PublishedRevisionID == nil) != (old.PublishedRevisionID == nil) || len(history.Revisions) != len(old.Revisions) {
			t.Fatalf("linking changed the editorial state of %s: %+v, was %+v", slug, history, old)
		}
	}

	// Only the published translation is public.
	if article, err := store.GetPublished(ctx, "chao-mung"); err != nil || article.Title != "Chào mừng" {
		t.Fatalf("published translation = %+v, %v", article, err)
	}
	if _, err := store.GetPublished(ctx, "welcome"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("draft translation error = %v", err)
	}
	// Editing one translation changes neither the other nor its public page.
	if err := store.SaveDraft(ctx, "welcome", "Welcome, readers", "Updated English text.", before["welcome"].LockVersion); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "welcome"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDraft(ctx, "chao-mung", "Chào mừng bạn đọc", "Bản nháp mới.", before["chao-mung"].LockVersion); err != nil {
		t.Fatal(err)
	}
	if article, err := store.GetPublished(ctx, "chao-mung"); err != nil || article.Title != "Chào mừng" || article.Body != "Nội dung tiếng Việt." {
		t.Fatalf("Vietnamese public page after its own draft edit = %+v, %v", article, err)
	}
	if article, err := store.GetPublished(ctx, "welcome"); err != nil || article.Title != "Welcome, readers" || article.Body != "Updated English text." {
		t.Fatalf("English public page = %+v, %v", article, err)
	}
	if history, err := store.GetHistory(ctx, "welcome"); err != nil || history.LockVersion != before["welcome"].LockVersion+1 {
		t.Fatalf("English lock version = %+v, %v", history, err)
	}
	group[0].Published = true
	if got, err := store.Translations(ctx, "welcome"); err != nil || !slices.Equal(got, group) {
		t.Fatalf("group after publishing the English article = %v, %v", got, err)
	}
}

func TestTranslationGroupRules(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	for _, slug := range []string{"goc", "ban-dich", "ban-khac", "rieng"} {
		if err := store.CreateDraft(ctx, slug, "Tiêu đề", "Nội dung."); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := store.Translations(ctx, "goc"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("article without a language = %#v, %v", got, err)
	}
	if err := store.SetTranslation(ctx, "ban-dich", "en", "goc"); !errors.Is(err, content.ErrInvalid) {
		t.Fatalf("joining an article without a language error = %v", err)
	}
	for _, language := range []string{"", "v", "vietnamese", "vi_VN", "vi-", "en-" + strings.Repeat("a", 33)} {
		if err := store.SetTranslation(ctx, "goc", language, ""); !errors.Is(err, content.ErrInvalid) {
			t.Errorf("language %q error = %v", language, err)
		}
	}
	if err := store.SetTranslation(ctx, "goc", "vi", ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTranslation(ctx, "ban-dich", "pt-BR", "goc"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTranslation(ctx, "ban-khac", "pt-br", "ban-dich"); !errors.Is(err, content.ErrDuplicate) {
		t.Fatalf("second article in the same language error = %v", err)
	}
	if err := store.SetTranslation(ctx, "rieng", "vi", ""); err != nil {
		t.Fatalf("the same language in another group: %v", err)
	}
	for _, missing := range [][2]string{{"khong-co", ""}, {"ban-khac", "khong-co"}} {
		if err := store.SetTranslation(ctx, missing[0], "en", missing[1]); !errors.Is(err, content.ErrNotFound) {
			t.Errorf("SetTranslation(%q, of %q) error = %v", missing[0], missing[1], err)
		}
	}
	if _, err := store.Translations(ctx, "khong-co"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("Translations of a missing article error = %v", err)
	}
	// Changing the language keeps the group.
	if err := store.SetTranslation(ctx, "ban-dich", "en", ""); err != nil {
		t.Fatal(err)
	}
	want := []content.Translation{{Slug: "ban-dich", Language: "en"}, {Slug: "goc", Language: "vi"}}
	if got, err := store.Translations(ctx, "goc"); err != nil || !slices.Equal(got, want) {
		t.Fatalf("group after a language change = %v, %v", got, err)
	}
	// Leaving a group and starting a new one does not reattach old members.
	if err := store.RemoveTranslation(ctx, "goc"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTranslation(ctx, "goc", "vi", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Translations(ctx, "goc"); err != nil || !slices.Equal(got, []content.Translation{{Slug: "goc", Language: "vi"}}) {
		t.Fatalf("new group = %v, %v", got, err)
	}
	if got, err := store.Translations(ctx, "ban-dich"); err != nil || !slices.Equal(got, want[:1]) {
		t.Fatalf("remaining member = %v, %v", got, err)
	}
	// Moving into another group checks the language there.
	if err := store.SetTranslation(ctx, "rieng", "vi", "ban-dich"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTranslation(ctx, "goc", "vi", "ban-dich"); !errors.Is(err, content.ErrDuplicate) {
		t.Fatalf("moving into a group with the same language error = %v", err)
	}
	if err := store.RemoveTranslation(ctx, "khong-co"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("removing a missing article error = %v", err)
	}
}
