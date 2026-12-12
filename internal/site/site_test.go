package site_test

import (
	"errors"
	"io"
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

// realRequest issues a request against a live httptest server so net/http
// applies HEAD semantics (empty body, GET Content-Length preserved) that
// httptest.ResponseRecorder bypasses.
func realRequest(t *testing.T, server *httptest.Server, method, path string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, body
}

func TestPublicRoutesCacheHeadersAndHEAD(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	const (
		publishedSlug  = "bai-viet-da-xuat-ban"
		publishedTitle = "Bài viết đã xuất bản"
		draftSlug      = "bai-viet-nhap"
	)
	if err := store.CreateDraft(ctx, publishedSlug, publishedTitle, "Nội dung đã xuất bản."); err != nil {
		t.Fatal(err)
	}
	if err := store.Publish(ctx, publishedSlug); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateDraft(ctx, draftSlug, "Bài viết nháp", "Nội dung nháp."); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(site.New(store))
	defer server.Close()

	const (
		htmlContentType = "text/html; charset=utf-8"
		cacheNoCache    = "no-cache"
		cacheNoStore    = "no-store"
		nosniff         = "nosniff"
	)

	for _, route := range []struct {
		name string
		path string
	}{
		{name: "index", path: "/"},
		{name: "published details", path: "/articles/" + publishedSlug},
	} {
		t.Run(route.name+" "+http.MethodGet, func(t *testing.T) {
			response, body := realRequest(t, server, http.MethodGet, route.path)
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, body = %s", response.StatusCode, body)
			}
			if got := response.Header.Get("Cache-Control"); got != cacheNoCache {
				t.Fatalf("Cache-Control = %q, want %q", got, cacheNoCache)
			}
			if got := response.Header.Get("Content-Type"); got != htmlContentType {
				t.Fatalf("Content-Type = %q, want %q", got, htmlContentType)
			}
			if got := response.Header.Get("X-Content-Type-Options"); got != nosniff {
				t.Fatalf("X-Content-Type-Options = %q, want %q", got, nosniff)
			}
			if len(body) == 0 {
				t.Fatal("GET response body is empty")
			}
		})
		t.Run(route.name+" "+http.MethodHead, func(t *testing.T) {
			getResponse, getBody := realRequest(t, server, http.MethodGet, route.path)
			if getResponse.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, body = %s", getResponse.StatusCode, getBody)
			}
			if got := getResponse.Header.Get("Cache-Control"); got != cacheNoCache {
				t.Fatalf("Cache-Control = %q, want %q", got, cacheNoCache)
			}
			if got := getResponse.Header.Get("Content-Type"); got != htmlContentType {
				t.Fatalf("Content-Type = %q, want %q", got, htmlContentType)
			}
			if got := getResponse.Header.Get("X-Content-Type-Options"); got != nosniff {
				t.Fatalf("X-Content-Type-Options = %q, want %q", got, nosniff)
			}
			if len(getBody) == 0 {
				t.Fatal("GET response body is empty")
			}
			getContentLength := getResponse.ContentLength

			headResponse, headBody := realRequest(t, server, http.MethodHead, route.path)
			if headResponse.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, body = %s", headResponse.StatusCode, headBody)
			}
			if got := headResponse.Header.Get("Cache-Control"); got != cacheNoCache {
				t.Fatalf("Cache-Control = %q, want %q", got, cacheNoCache)
			}
			if got := headResponse.Header.Get("Content-Type"); got != htmlContentType {
				t.Fatalf("Content-Type = %q, want %q", got, htmlContentType)
			}
			if got := headResponse.Header.Get("X-Content-Type-Options"); got != nosniff {
				t.Fatalf("X-Content-Type-Options = %q, want %q", got, nosniff)
			}
			if len(headBody) != 0 {
				t.Fatalf("HEAD response body = %q, want empty", headBody)
			}
			if headResponse.ContentLength != getContentLength {
				t.Fatalf("HEAD Content-Length = %d, want GET Content-Length %d", headResponse.ContentLength, getContentLength)
			}
		})
	}

	var getContentLength int64
	t.Run("draft details "+http.MethodGet, func(t *testing.T) {
		response, body := realRequest(t, server, http.MethodGet, "/articles/"+draftSlug)
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusNotFound)
		}
		if got := response.Header.Get("Cache-Control"); got != cacheNoStore {
			t.Fatalf("Cache-Control = %q, want %q", got, cacheNoStore)
		}
		if len(body) == 0 {
			t.Fatal("GET response body is empty")
		}
		getContentLength = response.ContentLength
	})
	t.Run("draft details "+http.MethodHead, func(t *testing.T) {
		response, body := realRequest(t, server, http.MethodHead, "/articles/"+draftSlug)
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusNotFound)
		}
		if got := response.Header.Get("Cache-Control"); got != cacheNoStore {
			t.Fatalf("Cache-Control = %q, want %q", got, cacheNoStore)
		}
		if len(body) != 0 {
			t.Fatalf("HEAD response body = %q, want empty", body)
		}
		if response.ContentLength != getContentLength {
			t.Fatalf("HEAD Content-Length = %d, want GET Content-Length %d", response.ContentLength, getContentLength)
		}
	})
}
