package site_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestOldArticlePathsRedirect(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	for _, slug := range []string{"bai-moi", "bai-song", "ban-nhap"} {
		if err := store.CreateDraft(ctx, slug, "Bài "+slug, "Nội dung."); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"bai-moi", "bai-song"} {
		if err := store.Publish(ctx, slug); err != nil {
			t.Fatal(err)
		}
	}
	for old, target := range map[string]string{"duong-dan-cu": "bai-moi", "bai-song": "bai-moi", "nhap-cu": "ban-nhap"} {
		if err := store.SetRedirect(ctx, old, target); err != nil {
			t.Fatal(err)
		}
	}
	handler := site.New(store)

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, "/articles/duong-dan-cu", nil))
		if response.Code != http.StatusMovedPermanently || response.Header().Get("Location") != "/articles/bai-moi" {
			t.Fatalf("%s old path = %d, Location %q", method, response.Code, response.Header().Get("Location"))
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s redirect cache policy = %q", method, response.Header().Get("Cache-Control"))
		}
	}
	if response := get(handler, "/articles/bai-moi"); response.Code != http.StatusOK {
		t.Fatalf("redirect target = %d", response.Code)
	}
	// A live article is served even when its slug also has a mapping.
	if response := get(handler, "/articles/bai-song"); response.Code != http.StatusOK {
		t.Fatalf("live article with a mapping = %d, Location %q", response.Code, response.Header().Get("Location"))
	}
	for _, path := range []string{"/articles/khong-co", "/articles/nhap-cu", "/articles/ban-nhap"} {
		if response := get(handler, path); response.Code != http.StatusNotFound || response.Header().Get("Location") != "" {
			t.Fatalf("%s = %d, Location %q; want 404 without a redirect", path, response.Code, response.Header().Get("Location"))
		}
	}
}
