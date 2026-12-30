package site_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestPublishedReadingTime(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := site.New(store)

	// Splitting "reading" across runs must not push 200 words to 201.
	prefix := strings.Repeat("text ", 198)
	for _, tc := range []struct {
		slug   string
		body   string
		blocks []content.Block
		want   string
	}{
		{slug: "short", body: "Hello!", want: "1 phút đọc"},
		{slug: "paragraphs", body: strings.Repeat("word ", 199) + "end\n\nNext", want: "2 phút đọc"},
		{slug: "unicode", body: strings.Repeat("Xin\u00a0chào ", 100) + "world!", want: "2 phút đọc"},
		{
			slug: "structured",
			body: "Title\n" + prefix + "reading",
			blocks: []content.Block{
				{Kind: "heading", Runs: []content.Run{{Text: "Title"}}},
				{Kind: "paragraph", Runs: []content.Run{
					{Text: prefix + "read", Bold: true},
					{Text: "ing", Href: "https://example.org/read"},
				}},
			},
			want: "1 phút đọc",
		},
	} {
		t.Run(tc.slug, func(t *testing.T) {
			draft := content.Draft{Title: "Bài viết", Body: tc.body, Blocks: tc.blocks}
			if err := store.Create(ctx, tc.slug, draft, nil); err != nil {
				t.Fatal(err)
			}
			if err := store.Publish(ctx, tc.slug); err != nil {
				t.Fatal(err)
			}
			response := get(handler, "/articles/"+tc.slug)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Khoảng "+tc.want) {
				t.Fatalf("article status = %d, want 200 with %q", response.Code, tc.want)
			}
		})
	}
}
