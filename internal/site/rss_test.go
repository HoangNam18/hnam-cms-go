package site_test

import (
	"encoding/xml"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestRSSPublishesOnlyPublicArticles(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	const slug = "ready"
	const title = "Bài viết <mới> & đã xuất bản"
	const origin = "https://cms.example.com"
	for draftSlug, draftTitle := range map[string]string{slug: title, "hidden": "Visible only to editors"} {
		if err := store.CreateDraft(ctx, draftSlug, draftTitle, "Nội dung."); err != nil {
			t.Fatal(err)
		}
	}
	handler, err := site.NewWithOrigin(store, origin)
	if err != nil {
		t.Fatal(err)
	}
	type item struct {
		Title   string `xml:"title"`
		Link    string `xml:"link"`
		GUID    string `xml:"guid"`
		PubDate string `xml:"pubDate"`
	}
	read := func() []item {
		t.Helper()
		response := get(handler, "/rss.xml")
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/rss+xml; charset=utf-8" {
			t.Fatalf("status = %d, content-type = %q, body = %s", response.Code, response.Header().Get("Content-Type"), response.Body.String())
		}
		if strings.Contains(response.Body.String(), "hidden") || strings.Contains(response.Body.String(), "Visible only to editors") {
			t.Fatalf("draft leaked into feed: %s", response.Body.String())
		}
		var doc struct {
			XMLName xml.Name `xml:"rss"`
			Version string   `xml:"version,attr"`
			Link    string   `xml:"channel>link"`
			Items   []item   `xml:"channel>item"`
		}
		if err := xml.Unmarshal(response.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Version != "2.0" || doc.Link != origin+"/" {
			t.Fatalf("version = %q, channel link = %q", doc.Version, doc.Link)
		}
		return doc.Items
	}
	if items := read(); len(items) != 0 {
		t.Fatalf("unpublished items = %+v", items)
	}
	if err := store.Publish(ctx, slug); err != nil {
		t.Fatal(err)
	}
	items := read()
	wantLink := origin + "/articles/" + slug
	if len(items) != 1 || items[0].Title != title || items[0].Link != wantLink || items[0].GUID != wantLink {
		t.Fatalf("published items = %+v", items)
	}
	published, err := store.GetPublished(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	gotDate, err := time.Parse(time.RFC1123Z, items[0].PubDate)
	if err != nil || !gotDate.Equal(published.PublishedAt) {
		t.Fatalf("pubDate = %q, parsed err = %v, want %v", items[0].PubDate, err, published.PublishedAt)
	}
}
