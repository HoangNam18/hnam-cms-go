package site

import (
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
