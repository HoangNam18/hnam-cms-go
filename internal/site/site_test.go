package site_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestPublishingAcrossConnectionsAndRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cms with spaces.db")
	reader, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close() })
	writer, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { writer.Close() })

	const (
		slug  = "bai-viet-dau-tien"
		title = "Bài viết đầu tiên"
		body  = "Dòng đầu & dòng tiếp theo."
	)
	if err := writer.CreateDraft(ctx, slug, title, body); err != nil {
		t.Fatal(err)
	}
	if err := writer.CreateDraft(ctx, slug, "Cập nhật ngoài ý muốn", body); !errors.Is(err, content.ErrDuplicate) {
		t.Fatalf("duplicate draft error = %v", err)
	}
	if err := writer.Publish(ctx, "chua-ton-tai"); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("unknown article error = %v", err)
	}

	handler := site.New(reader)
	if response := get(handler, "/"); response.Code != http.StatusOK || strings.Contains(response.Body.String(), title) {
		t.Fatalf("draft appeared in index or index failed: %d %s", response.Code, response.Body.String())
	}
	articlePath := "/articles/" + slug
	if response := get(handler, articlePath); response.Code != http.StatusNotFound || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("draft response = %d, cache = %q", response.Code, response.Header().Get("Cache-Control"))
	}
	if err := writer.Publish(ctx, slug); err != nil {
		t.Fatal(err)
	}
	if response := get(handler, "/"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), articlePath) {
		t.Fatalf("published article missing from index: %d %s", response.Code, response.Body.String())
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	response := get(site.New(restarted), articlePath)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), title) || !strings.Contains(response.Body.String(), "Dòng đầu &amp; dòng tiếp theo.") {
		t.Fatalf("article missing or incorrectly rendered after reopening: %d %s", response.Code, response.Body.String())
	}
}

func get(handler http.Handler, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response
}
