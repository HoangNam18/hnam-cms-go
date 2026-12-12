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

	// Check landmarks and their targets semantically (attribute values and
	// document order), not exact class/CSS-rule strings, so restyling the
	// pages does not break this test.
	attr := func(tag, name string) string {
		m := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\s*=\s*"([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return m[1]
	}
	mainPattern := regexp.MustCompile(`(?is)<main\b[^>]*>`)
	anchorPattern := regexp.MustCompile(`(?is)<a\b[^>]*>`)
	h1Pattern := regexp.MustCompile(`(?is)<h1\b[^>]*>`)
	h2Pattern := regexp.MustCompile(`(?is)<h2\b[^>]*>`)
	tabIndexPattern := regexp.MustCompile(`(?i)tabindex\s*=\s*"([^"]*)"`)
	// A visible focus indicator, whatever its exact values.
	focusOutlinePattern := regexp.MustCompile(`(?is):focus[^{]*\{[^}]*\boutline\s*:`)

	for name, body := range map[string]string{"index": index, "article": article} {
		if count := len(h1Pattern.FindAllStringIndex(body, -1)); count != 1 {
			t.Errorf("%s: <h1> count = %d, want 1", name, count)
		}
		if htmlTag := regexp.MustCompile(`(?is)<html\b[^>]*>`).FindString(body); attr(htmlTag, "lang") != "vi" {
			t.Errorf("%s: <html> lang = %q, want %q", name, attr(htmlTag, "lang"), "vi")
		}
		if !regexp.MustCompile(`(?is)<meta\b[^>]*\bname\s*=\s*"viewport"`).MatchString(body) {
			t.Errorf("%s: missing viewport meta", name)
		}
		if style := regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`).FindStringSubmatch(body); style == nil || !focusOutlinePattern.MatchString(style[1]) {
			t.Errorf("%s: stylesheet has no :focus rule declaring an outline", name)
		}

		mainLocs := mainPattern.FindAllStringIndex(body, -1)
		if len(mainLocs) != 1 {
			t.Errorf("%s: <main> count = %d, want 1", name, len(mainLocs))
			continue
		}
		mainTag := body[mainLocs[0][0]:mainLocs[0][1]]
		mainID := attr(mainTag, "id")
		if mainID == "" {
			t.Errorf("%s: <main> has no id for the skip link to target", name)
		} else if count := strings.Count(body, `id="`+mainID+`"`); count != 1 {
			t.Errorf("%s: id %q occurs %d times, want 1", name, mainID, count)
		}
		if got := attr(mainTag, "tabindex"); got != "-1" {
			t.Errorf("%s: <main> tabindex = %q, want -1 so it can receive skip-link focus", name, got)
		}

		anchorLocs := anchorPattern.FindAllStringIndex(body, -1)
		if len(anchorLocs) == 0 {
			t.Errorf("%s: no anchors found", name)
			continue
		}
		firstAnchor := body[anchorLocs[0][0]:anchorLocs[0][1]]
		if href := attr(firstAnchor, "href"); href != "#"+mainID {
			t.Errorf("%s: first link href = %q, want skip link to #%s", name, href, mainID)
		}
		if anchorLocs[0][0] >= mainLocs[0][0] {
			t.Errorf("%s: skip link must precede <main>", name)
		}
		for _, loc := range anchorLocs {
			if href := attr(body[loc[0]:loc[1]], "href"); href == "" {
				t.Errorf("%s: anchor without href is not keyboard focusable: %s", name, body[loc[0]:loc[1]])
			}
		}
		tabIndexes := tabIndexPattern.FindAllStringSubmatch(body, -1)
		if len(tabIndexes) != 1 || tabIndexes[0][1] != "-1" {
			t.Errorf("%s: tabindex values = %v, want only the main target -1", name, tabIndexes)
		}
	}

	if count := len(h2Pattern.FindAllStringIndex(index, -1)); count != len(published) {
		t.Errorf("index: <h2> count = %d, want %d", count, len(published))
	}
	h1Loc := h1Pattern.FindStringIndex(index)
	mainLoc := mainPattern.FindStringIndex(index)
	previous := -1
	for _, summary := range published {
		pattern := `(?is)<h2\b[^>]*>\s*<a\b[^>]*\bhref\s*=\s*"/articles/` + regexp.QuoteMeta(summary.Slug) + `"[^>]*>`
		loc := regexp.MustCompile(pattern).FindStringIndex(index)
		if loc == nil {
			t.Errorf("index: missing article heading link for %q in:\n%s", summary.Slug, index)
			continue
		}
		if loc[0] <= previous || (h1Loc != nil && loc[0] < h1Loc[1]) || (mainLoc != nil && loc[0] < mainLoc[0]) {
			t.Errorf("index: article link %q out of order (want after the <h1>, inside <main>, in published order)", summary.Slug)
		}
		previous = loc[0]
	}

	if count := len(h2Pattern.FindAllStringIndex(article, -1)); count != 0 {
		t.Errorf("article: <h2> count = %d, want 0", count)
	}
	navPattern := regexp.MustCompile(`(?is)<nav\b[^>]*\baria-label\s*=\s*"[^"]+"[^>]*>\s*<a\b[^>]*\bhref\s*=\s*"/"[^>]*>`)
	if navLoc := navPattern.FindStringIndex(article); navLoc == nil {
		t.Errorf("article: missing labelled back navigation landmark in:\n%s", article)
	} else if articleMainLoc := mainPattern.FindStringIndex(article); articleMainLoc == nil || navLoc[0] >= articleMainLoc[0] {
		t.Errorf("article: back navigation must precede <main>")
	} else if firstAnchorLoc := anchorPattern.FindStringIndex(article); firstAnchorLoc == nil || firstAnchorLoc[0] >= navLoc[0] {
		t.Errorf("article: skip link must precede the back navigation")
	}
	titlePattern := regexp.MustCompile(`(?is)<h1\b[^>]*>` + regexp.QuoteMeta(published[0].Title) + `</h1>`)
	if !titlePattern.MatchString(article) {
		t.Errorf("article: <h1> does not contain %q in:\n%s", published[0].Title, article)
	}
}

func get(handler http.Handler, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	return response
}
