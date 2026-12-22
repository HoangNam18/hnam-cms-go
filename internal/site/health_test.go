package site

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"hnamcms/internal/content"
)

func TestHealthReadiness(t *testing.T) {
	store, err := content.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := New(store)

	check := func(wantStatus int, wantBody string) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if response.Code != wantStatus || response.Body.String() != wantBody {
			t.Fatalf("health response = %d %q; want %d %q", response.Code, response.Body.String(), wantStatus, wantBody)
		}
		if got := response.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q; want no-store", got)
		}
	}
	check(http.StatusOK, "ready\n")
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	check(http.StatusServiceUnavailable, "not ready\n")
}

func TestHealthReadinessWithIncompletePublicSchema(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "readiness.db")
	store, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	handler := New(store)

	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		return response
	}
	if got := get("/"); got.Code != http.StatusOK {
		t.Fatalf("healthy empty listing = %d; want 200", got.Code)
	}
	if got := get("/healthz"); got.Code != http.StatusOK || got.Body.String() != "ready\n" {
		t.Fatalf("healthy empty readiness = %d %q; want 200 ready", got.Code, got.Body.String())
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "DROP TABLE article_revisions"); err != nil {
		t.Fatal(err)
	}

	if got := get("/"); got.Code != http.StatusInternalServerError {
		t.Fatalf("listing with incomplete schema = %d; want 500", got.Code)
	}
	got := get("/healthz")
	if got.Code != http.StatusServiceUnavailable || got.Body.String() != "not ready\n" {
		t.Fatalf("readiness with incomplete schema = %d %q; want 503 not ready", got.Code, got.Body.String())
	}
	if cache := got.Header().Get("Cache-Control"); cache != "no-store" {
		t.Errorf("Cache-Control = %q; want no-store", cache)
	}
}
