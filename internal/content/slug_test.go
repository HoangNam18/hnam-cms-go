package content_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
)

func TestCreateDraftSlugValidation(t *testing.T) {
	ctx := t.Context()
	title := "Tieu de bai viet"
	body := "Noi dung bai viet."

	// Slugs at the 120/121-byte boundaries.
	slug120 := strings.Repeat("a", 120)
	slug121 := strings.Repeat("a", 121)

	tests := []struct {
		name    string
		slug    string
		wantErr bool
	}{
		{name: "empty", slug: "", wantErr: true},
		{name: "uppercase", slug: "Hello-World", wantErr: true},
		{name: "repeated dash", slug: "a--b", wantErr: true},
		{name: "trailing dash", slug: "a-", wantErr: true},
		{name: "leading dash", slug: "-a", wantErr: true},
		{name: "valid single word", slug: "hello", wantErr: false},
		{name: "valid multi word", slug: "bai-viet-dau-tien", wantErr: false},
		{name: "valid 120 bytes", slug: slug120, wantErr: false},
		{name: "invalid 121 bytes", slug: slug121, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cms.db")
			store, err := content.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()

			err = store.CreateDraft(ctx, test.slug, title, body)
			if (err != nil) != test.wantErr {
				t.Fatalf("CreateDraft(%q) error = %v, wantErr = %v", test.slug, err, test.wantErr)
			}
			if err != nil {
				return
			}

			// A second CreateDraft with the same slug must return ErrDuplicate.
			if err := store.CreateDraft(ctx, test.slug, "Tieu de khac", "Noi dung khac."); !errors.Is(err, content.ErrDuplicate) {
				t.Fatalf("second CreateDraft(%q) error = %v, want ErrDuplicate", test.slug, err)
			}

			// Reading the article back through the public view confirms
			// the original data was preserved (authorized editors can
			// also read drafts, but the public view only exposes
			// published articles).
			if err := store.Publish(ctx, test.slug); err != nil {
				t.Fatalf("Publish(%q) error = %v", test.slug, err)
			}
			article, err := store.GetPublished(ctx, test.slug)
			if err != nil {
				t.Fatalf("GetPublished(%q) error = %v", test.slug, err)
			}
			if article.Slug != test.slug || article.Title != title || article.Body != body {
				t.Fatalf("GetPublished(%q) = {Slug:%q Title:%q Body:%q}, want original {Slug:%q Title:%q Body:%q}",
					test.slug, article.Slug, article.Title, article.Body, test.slug, title, body)
			}
		})
	}
}
