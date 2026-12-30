package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/admin"
	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestAccessLogsPublicAndAdminRoutesWithoutSecrets(t *testing.T) {
	store, err := content.Open(t.Context(), filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	const origin = "https://cms.example.test"
	if err := store.CreateUser(t.Context(), "logging-editor", "editor", []byte("valid-password-secret")); err != nil {
		t.Fatal(err)
	}
	handler, err := admin.New(store, site.New(store), origin, &net.TCPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	var session *http.Cookie
	handler = accessLogger(handler, slog.New(slog.NewJSONHandler(&logs, nil)))
	cases := []struct {
		method, url, route, requestOrigin, body string
		status                                  int
	}{
		{"GET", "/healthz?token=query-secret", "/healthz", origin, "", 200},
		{"HEAD", "/healthz", "/healthz", origin, "", 200},
		{"POST", "/healthz", "unmatched", origin, "", 405},
		{"GET", "/articles/private-slug", "/articles/{slug}", origin, "", 404},
		{"GET", "/unknown-secret", "unmatched", origin, "", 404},
		{"GET", "/admin/", "/admin/{$}", origin, "", 200},
		{"GET", "/api/v1/articles/private-slug", "/api/v1/articles/{slug}", origin, "", 401},
		{"POST", "/api/v1/auth/login", "/api/v1/auth/login", origin, `{"username":"unknown","password":"password-secret"}`, 401},
		{"POST", "/api/v1/articles", "/api/v1/articles", "https://foreign.example.test", `{"body":"body-secret"}`, 403},
		{"POST", "/api/v1/auth/login", "/api/v1/auth/login", origin, `{"username":"logging-editor","password":"valid-password-secret"}`, 200},
		{"POST", "/api/v1/articles", "/api/v1/articles", origin, `{"slug":"private-slug","title":"Title","body":"body-secret"}`, 201},
		{"POST", "/api/v1/auth/logout", "/api/v1/auth/logout", origin, "", 204},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.url, func(t *testing.T) {
			logs.Reset()
			req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
			req.Header.Set("Origin", tc.requestOrigin)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", "csrf-secret")
			if session != nil {
				req.AddCookie(session)
			} else {
				req.AddCookie(&http.Cookie{Name: "hnam_session", Value: "cookie-secret"})
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.status, response.Body)
			}
			if tc.url == "/api/v1/auth/login" && response.Code == 200 {
				cookies := response.Result().Cookies()
				if len(cookies) != 1 {
					t.Fatal("successful login did not return a session")
				}
				session = cookies[0]
			}
			if session != nil && strings.Contains(logs.String(), session.Value) {
				t.Fatal("access log exposed authenticated session")
			}
			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			if len(lines) != 1 {
				t.Fatalf("expected one access log, got %d: %s", len(lines), logs.String())
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
				t.Fatal(err)
			}
			if record["method"] != tc.method || record["route"] != tc.route || record["status"] != float64(tc.status) {
				t.Fatalf("unexpected access log: %+v", record)
			}
			if duration, ok := record["duration_ms"].(float64); !ok || duration < 0 {
				t.Fatalf("invalid duration: %+v", record)
			}
			for _, secret := range []string{"query-secret", "private-slug", "unknown-secret", "password-secret", "body-secret", "csrf-secret", "cookie-secret"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("access log exposed %q", secret)
				}
			}
		})
	}
}
