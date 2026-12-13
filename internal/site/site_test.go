package site_test

import (
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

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

// TestIndexOrdersEqualTimestampsByAscendingSlug pins the public index order
// when several articles share a publishing timestamp: tied rows render in
// ascending slug order, regardless of insertion or publishing order, and
// draft rows never appear.
func TestIndexOrdersEqualTimestampsByAscendingSlug(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	// Insert and publish in reverse slug order so the expected rendering
	// cannot be explained by insertion order.
	tied := []struct {
		slug, title string
	}{
		{"gamma-post", "Gamma post"},
		{"beta-post", "Beta post"},
		{"alpha-post", "Alpha post"},
	}
	for _, article := range tied {
		if err := store.CreateDraft(ctx, article.slug, article.title, "Nội dung."); err != nil {
			t.Fatal(err)
		}
		if err := store.Publish(ctx, article.slug); err != nil {
			t.Fatal(err)
		}
	}
	// A draft whose slug sorts before every tied row must stay off the index.
	const (
		draftSlug  = "aaa-draft"
		draftTitle = "Draft that must not render"
	)
	if err := store.CreateDraft(ctx, draftSlug, draftTitle, "Nội dung nháp."); err != nil {
		t.Fatal(err)
	}

	// Publish sets published_at from the current time with one-second
	// resolution, so force the three rows to an identical timestamp to
	// make the tie deterministic.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	result, err := raw.ExecContext(ctx,
		"UPDATE articles SET published_at = ? WHERE slug IN (?, ?, ?)",
		int64(1700000000), "alpha-post", "beta-post", "gamma-post")
	if err != nil {
		t.Fatal(err)
	}
	if updated, err := result.RowsAffected(); err != nil || updated != 3 {
		t.Fatalf("tied rows updated = %d, err = %v, want 3", updated, err)
	}

	response := get(site.New(store), "/")
	if response.Code != http.StatusOK {
		t.Fatalf("index status = %d, body = %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	alpha := strings.Index(body, "/articles/alpha-post")
	beta := strings.Index(body, "/articles/beta-post")
	gamma := strings.Index(body, "/articles/gamma-post")
	if alpha < 0 || beta < 0 || gamma < 0 {
		t.Fatalf("published article missing from index: %s", body)
	}
	if !(alpha < beta && beta < gamma) {
		t.Fatalf("tied articles not in ascending slug order (alpha=%d beta=%d gamma=%d): %s", alpha, beta, gamma, body)
	}
	if strings.Contains(body, draftSlug) || strings.Contains(body, draftTitle) {
		t.Fatalf("draft appeared in index: %s", body)
	}
}

func get(handler http.Handler, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response
}
