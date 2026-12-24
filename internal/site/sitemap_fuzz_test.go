package site

import (
	"encoding/xml"
	"net/url"
	"strings"
	"testing"

	"hnamcms/internal/content"
)

func FuzzSitemapEscaping(f *testing.F) {
	for _, slug := range []string{"field-notes", "<tag>&value", "Tiếng Việt", "a/b", "\x00\r\xff", ""} {
		f.Add(slug)
	}
	f.Fuzz(func(t *testing.T, slug string) {
		const prefix = "https://example.test/articles/"
		data, err := RenderSitemap("https://example.test", []content.ArticleSummary{{Slug: slug}})
		if err != nil {
			t.Fatal(err)
		}
		var sitemap SitemapURLSet
		if err := xml.Unmarshal(data, &sitemap); err != nil {
			t.Fatal(err)
		}
		if len(sitemap.URLs) != 1 || !strings.HasPrefix(sitemap.URLs[0].Loc, prefix) {
			t.Fatalf("unexpected sitemap entries: %+v", sitemap.URLs)
		}
		segment := strings.TrimPrefix(sitemap.URLs[0].Loc, prefix)
		decoded, err := url.PathUnescape(segment)
		if err != nil || decoded != slug || strings.Contains(segment, "/") {
			t.Fatalf("invalid XML sitemap segment %q for %q: %v", segment, slug, err)
		}
	})
}
