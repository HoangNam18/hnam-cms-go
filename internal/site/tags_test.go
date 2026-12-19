package site_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestPublicTagListing(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.CreateTag(ctx, "du-lich", "Du lịch & ẩm thực"); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateTag(ctx, "trong", "Trống"); err != nil {
		t.Fatal(err)
	}
	for _, article := range []struct{ slug, title string }{{"da-lat", "Đà Lạt"}, {"hue", "Huế"}, {"nhap", "Bản nháp riêng"}} {
		if err := store.CreateDraft(ctx, article.slug, article.title, "Nội dung."); err != nil {
			t.Fatal(err)
		}
		if err := store.SetArticleTags(ctx, article.slug, []string{"du-lich"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"da-lat", "hue"} {
		if err := store.Publish(ctx, slug); err != nil {
			t.Fatal(err)
		}
	}
	handler := site.New(store)

	response := get(handler, "/tags/du-lich")
	body := response.Body.String()
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("tag page = %d, cache %q", response.Code, response.Header().Get("Cache-Control"))
	}
	for _, want := range []string{"<h1>Du lịch &amp; ẩm thực</h1>", `href="/articles/da-lat"`, `href="/articles/hue"`, `href="/"`} {
		if !strings.Contains(body, want) {
			t.Errorf("tag page lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, "nhap") || strings.Contains(body, "Bản nháp riêng") {
		t.Fatalf("draft appeared on the tag page: %s", body)
	}
	if response := get(handler, "/tags/trong"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Chưa có bài viết được xuất bản.") {
		t.Fatalf("empty tag page = %d: %s", response.Code, response.Body.String())
	}
	if response := get(handler, "/tags/khong-co"); response.Code != http.StatusNotFound || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unknown tag = %d, cache %q", response.Code, response.Header().Get("Cache-Control"))
	}
	if response := get(handler, "/"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "<h1>Bài viết</h1>") {
		t.Fatalf("index heading changed: %s", response.Body.String())
	}
}
