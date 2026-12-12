package site_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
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

func TestKeyboardAccessiblePublicPages(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	for _, article := range []struct{ slug, title string }{
		{"bai-viet-a", "Bài viết A"},
		{"bai-viet-b", "Bài viết B"},
	} {
		if err := store.CreateDraft(ctx, article.slug, article.title, "Nội dung."); err != nil {
			t.Fatal(err)
		}
		if err := store.Publish(ctx, article.slug); err != nil {
			t.Fatal(err)
		}
	}
	published, err := store.ListPublished(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(published) != 2 {
		t.Fatalf("published articles = %v", published)
	}

	handler := site.New(store)
	indexResponse := get(handler, "/")
	if indexResponse.Code != http.StatusOK {
		t.Fatalf("index status = %d", indexResponse.Code)
	}
	index := indexResponse.Body.String()
	articleResponse := get(handler, "/articles/"+published[0].Slug)
	if articleResponse.Code != http.StatusOK {
		t.Fatalf("article status = %d", articleResponse.Code)
	}
	article := articleResponse.Body.String()

	assertBefore := func(body, first, second string) {
		t.Helper()
		firstIndex, secondIndex := strings.Index(body, first), strings.Index(body, second)
		if firstIndex < 0 || secondIndex < 0 || firstIndex >= secondIndex {
			t.Errorf("expected %q before %q in:\n%s", first, second, body)
		}
	}

	const (
		skipLink = `<a class="skip-link" href="#main">Bỏ qua đến nội dung chính</a>`
		mainTag  = `<main id="main" tabindex="-1">`
		backNav  = `<nav aria-label="Điều hướng"><a href="/">Tất cả bài viết</a></nav>`
	)
	anchorPattern := regexp.MustCompile(`<a [^>]*>`)
	tabIndexPattern := regexp.MustCompile(`tabindex="([^"]*)"`)
	for name, body := range map[string]string{"index": index, "article": article} {
		if count := strings.Count(body, "<h1>"); count != 1 {
			t.Errorf("%s: <h1> count = %d, want 1", name, count)
		}
		for _, expected := range []string{
			`<html lang="vi">`,
			`<meta name="viewport" content="width=device-width, initial-scale=1">`,
			`padding: clamp(1.25rem, 6vw, 4rem)`,
			`a:focus, a:focus-visible { outline: 3px solid #19594e; outline-offset: 3px; }`,
			`.skip-link:focus { top: 1rem; }`,
			`.article-link { display: block; }`,
			`@media (forced-colors: active)`,
			mainTag,
		} {
			if !strings.Contains(body, expected) {
				t.Errorf("%s: missing %q in:\n%s", name, expected, body)
			}
		}
		assertBefore(body, skipLink, mainTag)
		for _, anchor := range anchorPattern.FindAllString(body, -1) {
			if !strings.Contains(anchor, "href=") {
				t.Errorf("%s: anchor without href is not keyboard focusable: %s", name, anchor)
			}
		}
		tabIndexes := tabIndexPattern.FindAllStringSubmatch(body, -1)
		if len(tabIndexes) != 1 || tabIndexes[0][1] != "-1" {
			t.Errorf("%s: tabindex values = %v, want only the main target -1", name, tabIndexes)
		}
	}

	if count := strings.Count(index, "<h2>"); count != len(published) {
		t.Errorf("index: <h2> count = %d, want %d", count, len(published))
	}
	assertBefore(index, "<h1>Bài viết</h1>", "<h2>")
	assertBefore(index, skipLink, mainTag)
	previous := -1
	for _, summary := range published {
		link := `<h2><a class="article-link" href="/articles/` + summary.Slug + `">`
		position := strings.Index(index, link)
		if position < 0 {
			t.Errorf("index: missing article heading link %q in:\n%s", link, index)
			continue
		}
		if position <= previous {
			t.Errorf("index: article link %q out of DOM order", summary.Slug)
		}
		previous = position
	}

	if count := strings.Count(article, "<h2>"); count != 0 {
		t.Errorf("article: <h2> count = %d, want 0", count)
	}
	if !strings.Contains(article, backNav) {
		t.Errorf("article: missing labelled back navigation in:\n%s", article)
	}
	assertBefore(article, skipLink, backNav)
	assertBefore(article, backNav, mainTag)
	if expected := "<h1>" + published[0].Title + "</h1>"; !strings.Contains(article, expected) {
		t.Errorf("article: missing %q in:\n%s", expected, article)
	}
}

func get(handler http.Handler, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response
}
