package site_test

import (
	"database/sql"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func parseSitemap(t *testing.T, body []byte) site.SitemapURLSet {
	t.Helper()
	var doc site.SitemapURLSet
	if err := xml.Unmarshal(body, &doc); err != nil {
		t.Fatalf("xml.Unmarshal sitemap: %v\n%s", err, body)
	}
	if doc.XMLName.Space != site.SitemapNamespace || doc.XMLName.Local != "urlset" {
		t.Fatalf("root element = {%s}%s, want {%s}urlset", doc.XMLName.Space, doc.XMLName.Local, site.SitemapNamespace)
	}
	return doc
}

func TestSitemapExcludesDraftsAndUpdatesOnPublish(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	if err := store.CreateDraft(ctx, "draft-only", "Draft Only", "Unpublished body."); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateDraft(ctx, "first-post", "First Post", "Published body."); err != nil {
		t.Fatal(err)
	}

	handler, err := site.NewWithOrigin(store, "https://example.com")
	if err != nil {
		t.Fatal(err)
	}

	res := get(handler, "/sitemap.xml")
	if res.Code != http.StatusOK {
		t.Fatalf("empty sitemap status = %d, body = %s", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Content-Type"); got != "application/xml; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := res.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := res.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	doc := parseSitemap(t, res.Body.Bytes())
	if len(doc.URLs) != 0 {
		t.Fatalf("urls before publish = %+v, want empty", doc.URLs)
	}
	if strings.Contains(res.Body.String(), "draft-only") || strings.Contains(res.Body.String(), "first-post") {
		t.Fatalf("draft slug leaked into sitemap: %s", res.Body.String())
	}

	if err := store.Publish(ctx, "first-post"); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	if _, err := raw.ExecContext(ctx, "UPDATE articles SET published_at = ? WHERE slug = ?", int64(1700000100), "first-post"); err != nil {
		t.Fatal(err)
	}

	res = get(handler, "/sitemap.xml")
	if res.Code != http.StatusOK {
		t.Fatalf("sitemap after first publish status = %d", res.Code)
	}
	doc = parseSitemap(t, res.Body.Bytes())
	if len(doc.URLs) != 1 {
		t.Fatalf("urls after first publish = %+v, want 1", doc.URLs)
	}
	if doc.URLs[0].Loc != "https://example.com/articles/first-post" {
		t.Fatalf("loc = %q", doc.URLs[0].Loc)
	}
	wantFirstLastMod := time.Unix(1700000100, 0).UTC().Format(time.RFC3339)
	if doc.URLs[0].LastMod != wantFirstLastMod {
		t.Fatalf("lastmod = %q, want %q", doc.URLs[0].LastMod, wantFirstLastMod)
	}

	// Saving an unpublished draft revision must not duplicate or alter the published sitemap entry.
	if err := store.SaveDraft(ctx, "first-post", "First Post v2 draft", "Unpublished revision body.", 1); err != nil {
		t.Fatal(err)
	}
	res = get(handler, "/sitemap.xml")
	if res.Code != http.StatusOK {
		t.Fatalf("sitemap after draft revision status = %d", res.Code)
	}
	doc = parseSitemap(t, res.Body.Bytes())
	if len(doc.URLs) != 1 || doc.URLs[0].Loc != "https://example.com/articles/first-post" || doc.URLs[0].LastMod != wantFirstLastMod {
		t.Fatalf("unpublished revision changed sitemap: %+v", doc.URLs)
	}
	if strings.Contains(res.Body.String(), "preview") || strings.Contains(res.Body.String(), "draft-only") {
		t.Fatalf("private content leaked into sitemap: %s", res.Body.String())
	}

	// Publishing a second article updates the sitemap immediately in published_at DESC, slug ASC order.
	if err := store.CreateDraft(ctx, "second-post", "Second Post", "Second body."); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "second-post"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "UPDATE articles SET published_at = ? WHERE slug = ?", int64(1700000200), "second-post"); err != nil {
		t.Fatal(err)
	}

	res = get(handler, "/sitemap.xml")
	if res.Code != http.StatusOK {
		t.Fatalf("sitemap after second publish status = %d", res.Code)
	}
	doc = parseSitemap(t, res.Body.Bytes())
	if len(doc.URLs) != 2 {
		t.Fatalf("urls after second publish = %+v, want 2", doc.URLs)
	}
	if doc.URLs[0].Loc != "https://example.com/articles/second-post" || doc.URLs[1].Loc != "https://example.com/articles/first-post" {
		t.Fatalf("unexpected url order: %+v", doc.URLs)
	}
	if strings.Contains(res.Body.String(), "draft-only") {
		t.Fatalf("draft appeared in sitemap: %s", res.Body.String())
	}

	// Unpublishing removes the article from the sitemap.
	if err := store.CreateUser(ctx, "pub", "publisher", []byte("a-strong-password-123")); err != nil {
		t.Fatal(err)
	}
	_, token, err := store.Login(ctx, "pub", "a-strong-password-123", "")
	if err != nil {
		t.Fatal(err)
	}
	history, err := store.GetHistory(ctx, "first-post")
	if err != nil {
		t.Fatal(err)
	}
	if history.PublishedRevisionID == nil {
		t.Fatal("expected published revision id for first-post")
	}
	if err := store.UnpublishAs(ctx, "first-post", content.Publication{
		RevisionID:  *history.PublishedRevisionID,
		LockVersion: history.LockVersion,
	}, token); err != nil {
		t.Fatal(err)
	}

	res = get(handler, "/sitemap.xml")
	if res.Code != http.StatusOK {
		t.Fatalf("sitemap after unpublish status = %d", res.Code)
	}
	doc = parseSitemap(t, res.Body.Bytes())
	if len(doc.URLs) != 1 || doc.URLs[0].Loc != "https://example.com/articles/second-post" {
		t.Fatalf("urls after unpublish = %+v, want only second-post", doc.URLs)
	}
}

func TestSitemapOriginHandling(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	if err := store.CreateDraft(ctx, "canonical-post", "Canonical Post", "Body."); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, "canonical-post"); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{
		"http://example.com",
		"https://example.com/",
		"https://example.com/subpath",
		"https://user:pass@example.com",
		"https://example.com?a=1",
		"ftp://example.com",
	} {
		if _, err := site.NewWithOrigin(store, bad); err == nil {
			t.Fatalf("NewWithOrigin(%q) succeeded, want error", bad)
		}
	}

	// Configured origin must override untrusted Host headers.
	handler, err := site.NewWithOrigin(store, "https://canonical.example")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	req.Host = "evil.example"
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
	}
	doc := parseSitemap(t, res.Body.Bytes())
	if len(doc.URLs) != 1 || doc.URLs[0].Loc != "https://canonical.example/articles/canonical-post" {
		t.Fatalf("unexpected sitemap urls = %+v", doc.URLs)
	}
	if strings.Contains(res.Body.String(), "evil.example") {
		t.Fatalf("untrusted host leaked into sitemap: %s", res.Body.String())
	}

	// Unconfigured fixed origin refuses to trust arbitrary Host headers.
	unconfigured, err := site.NewWithOrigin(store, "")
	if err != nil {
		t.Fatal(err)
	}
	res = httptest.NewRecorder()
	unconfigured.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if res.Code != http.StatusServiceUnavailable || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unconfigured origin response = %d cache=%q", res.Code, res.Header().Get("Cache-Control"))
	}
}

func TestSitemapEscapesXMLSpecialCharacters(t *testing.T) {
	rawURL := `https://example.com/articles/a&b?x=<tag>&y="quoted"&z='single'`
	body, err := site.RenderSitemapEntries([]site.SitemapURL{
		{
			Loc:     rawURL,
			LastMod: "2026-12-17T02:00:00Z",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	xmlText := string(body)
	if !strings.HasPrefix(xmlText, xml.Header) {
		t.Fatalf("missing XML header: %s", xmlText)
	}
	if strings.Contains(xmlText, "<tag>") || strings.Contains(xmlText, "a&b") {
		t.Fatalf("raw XML special characters were not escaped: %s", xmlText)
	}
	if !strings.Contains(xmlText, "&amp;") || !strings.Contains(xmlText, "&lt;tag&gt;") {
		t.Fatalf("expected XML entity escapes in output: %s", xmlText)
	}
	doc := parseSitemap(t, body)
	if len(doc.URLs) != 1 || doc.URLs[0].Loc != rawURL {
		t.Fatalf("round-trip parsed loc = %+v, want %q", doc.URLs, rawURL)
	}

	// Defensive escaping when RenderSitemap receives unusual characters in a summary.
	rendered, err := site.RenderSitemap("https://example.com", []content.ArticleSummary{
		{
			Slug:        `bad&<slug>"'`,
			PublishedAt: time.Unix(1700000000, 0).UTC(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed := parseSitemap(t, rendered)
	if len(parsed.URLs) != 1 || !strings.HasPrefix(parsed.URLs[0].Loc, "https://example.com/articles/") {
		t.Fatalf("unexpected defensive sitemap output: %+v", parsed.URLs)
	}
}
