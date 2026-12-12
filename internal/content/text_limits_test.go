package content_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
)

func TestTitleCharacterLimit(t *testing.T) {
	store := newStore(t)
	cases := []struct {
		name    string
		title   string
		wantErr bool
	}{
		{name: "200 ASCII characters", title: strings.Repeat("a", 200)},
		{name: "200 multibyte characters", title: strings.Repeat("é", 200)},
		{name: "201 ASCII characters", title: strings.Repeat("a", 201), wantErr: true},
		{name: "201 multibyte characters", title: strings.Repeat("é", 201), wantErr: true},
		{name: "empty", title: "", wantErr: true},
		{name: "blank", title: " \t\n ", wantErr: true},
		{name: "invalid UTF-8", title: string([]byte{'a', 0xff, 'b'}), wantErr: true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slug := fmt.Sprintf("title-%d", i)
			err := store.CreateDraft(t.Context(), slug, tc.title, "Nội dung hợp lệ.")
			if tc.wantErr {
				if err == nil {
					t.Fatal("CreateDraft accepted an invalid title")
				}
				return
			}
			if err != nil {
				t.Fatalf("CreateDraft rejected a valid title: %v", err)
			}
			if err := store.Publish(t.Context(), slug); err != nil {
				t.Fatal(err)
			}
			article, err := store.GetPublished(t.Context(), slug)
			if err != nil {
				t.Fatal(err)
			}
			if article.Title != tc.title {
				t.Fatalf("stored title = %q, want %q", article.Title, tc.title)
			}
		})
	}
}

func TestBodyByteLimit(t *testing.T) {
	store := newStore(t)
	cases := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{name: "exact 1 MiB", body: strings.Repeat("a", content.MaxBodyBytes)},
		{name: "exact 1 MiB multibyte", body: strings.Repeat("é", content.MaxBodyBytes/2)},
		{name: "one byte over", body: strings.Repeat("a", content.MaxBodyBytes+1), wantErr: true},
		{name: "one byte over multibyte", body: strings.Repeat("é", content.MaxBodyBytes/2) + "a", wantErr: true},
		{name: "empty", body: "", wantErr: true},
		{name: "blank", body: " \t\n ", wantErr: true},
		{name: "invalid UTF-8", body: string([]byte{'a', 0xff, 'b'}), wantErr: true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slug := fmt.Sprintf("body-%d", i)
			err := store.CreateDraft(t.Context(), slug, "Tiêu đề hợp lệ", tc.body)
			if tc.wantErr {
				if err == nil {
					t.Fatal("CreateDraft accepted an invalid body")
				}
				return
			}
			if err != nil {
				t.Fatalf("CreateDraft rejected a valid body: %v", err)
			}
			if err := store.Publish(t.Context(), slug); err != nil {
				t.Fatal(err)
			}
			article, err := store.GetPublished(t.Context(), slug)
			if err != nil {
				t.Fatal(err)
			}
			if article.Body != tc.body {
				t.Fatalf("stored body length = %d, want %d", len(article.Body), len(tc.body))
			}
		})
	}
}

func newStore(t *testing.T) *content.Store {
	t.Helper()
	store, err := content.Open(t.Context(), filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}
