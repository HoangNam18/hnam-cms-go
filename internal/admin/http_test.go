package admin

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
	"hnamcms/internal/site"
)

func TestEditorialPublicationRequiresPublisher(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	const origin = "https://cms.example.test"
	const password = "sample password for tests"
	handler, err := New(store, site.New(store), origin, &net.TCPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, body string, session *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if session != nil {
			r.AddCookie(session)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s returned %d instead of %d: %s", method, path, w.Code, status, w.Body)
		}
		return w
	}
	login := func(username, role string) *http.Cookie {
		t.Helper()
		if err := store.CreateUser(ctx, username, role, []byte(password)); err != nil {
			t.Fatal(err)
		}
		response := send("POST", "/api/v1/auth/login", `{"username":"`+username+`","password":"`+password+`"}`, nil, 200)
		cookies := response.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatal("login did not set a protected session cookie")
		}
		return cookies[0]
	}
	editor := login("staff", "editor")
	publisher := login("reviewer", "publisher")
	send("POST", "/api/v1/articles", `{"slug":"demo","title":"Demo","body":"First draft"}`, editor, 201)
	send("GET", "/articles/demo", "", nil, 404)
	history := send("GET", "/api/v1/articles/demo", "", editor, 200)
	var draft content.History
	if err := json.Unmarshal(history.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	request, err := json.Marshal(map[string]int64{"revision": draft.DraftRevisionID, "version": draft.LockVersion})
	if err != nil {
		t.Fatal(err)
	}
	send("POST", "/api/v1/articles/demo/publish", string(request), editor, 403)
	send("POST", "/api/v1/articles/demo/publish", string(request), publisher, 204)
	send("GET", "/articles/demo", "", nil, 200)

	const remove = "/api/v1/articles/demo/unpublish"
	send("POST", remove, string(request), nil, 401)
	send("POST", remove, string(request), editor, 403)
	send("GET", "/articles/demo", "", nil, 200)
	send("POST", remove, string(request), publisher, 204)
	send("POST", remove, string(request), publisher, 204)
	send("POST", "/api/v1/articles/demo/publish", string(request), publisher, 409)
	send("GET", "/articles/demo", "", nil, 404)
	history = send("GET", "/api/v1/articles/demo", "", editor, 200)
	var hidden content.History
	if err := json.Unmarshal(history.Body.Bytes(), &hidden); err != nil {
		t.Fatal(err)
	}
	if hidden.DraftRevisionID != draft.DraftRevisionID || hidden.LockVersion != draft.LockVersion+1 || hidden.PublishedRevisionID != nil {
		t.Fatal("unpublishing should retain the draft and advance its lock exactly once")
	}
	send("POST", "/api/v1/auth/logout", "", publisher, 204)
	send("GET", "/api/v1/auth/me", "", publisher, 401)
}

// Each JSON endpoint accepts a body of exactly its limit and answers a body
// one byte larger with 413 before changing anything.
func TestJSONBodyLimitsPerEndpoint(t *testing.T) {
	ctx := t.Context()
	store, err := content.Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	const origin = "https://cms.example.test"
	const password = "sample password for tests"
	handler, err := New(store, site.New(store), origin, &net.TCPAddr{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateUser(ctx, "reviewer", "publisher", []byte(password)); err != nil {
		t.Fatal(err)
	}
	var session *http.Cookie
	send := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if session != nil {
			r.AddCookie(session)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s with %d bytes returned %d instead of %d: %.200s", method, path, len(body), w.Code, status, w.Body)
		}
		if status == http.StatusRequestEntityTooLarge && strings.TrimSpace(w.Body.String()) != `{"error":"payload_too_large"}` {
			t.Fatalf("%s %s returned %q", method, path, w.Body)
		}
		return w
	}
	history := func(slug string) content.History {
		t.Helper()
		var h content.History
		if err := json.Unmarshal(send("GET", "/api/v1/articles/"+slug, "", 200).Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		return h
	}

	login := `{"username":"reviewer","password":"` + password + `"}`
	send("POST", "/api/v1/auth/login", padded(login, maxLoginBytes+1), 413)
	session = send("POST", "/api/v1/auth/login", padded(login, maxLoginBytes), 200).Result().Cookies()[0]

	send("POST", "/api/v1/articles", padded(`{"slug":"big","title":"Big","body":"First"}`, maxArticleBytes+1), 413)
	send("GET", "/api/v1/articles/big", "", 404)
	send("POST", "/api/v1/articles", padded(`{"slug":"big","title":"Big","body":"First"}`, maxArticleBytes), 201)

	edit := fmt.Sprintf(`{"title":"Big","body":"Second","version":%d}`, history("big").LockVersion)
	send("PUT", "/api/v1/articles/big/draft", padded(edit, maxArticleBytes+1), 413)
	send("PUT", "/api/v1/articles/big/draft", padded(edit, maxArticleBytes), 204)

	h := history("big")
	publish := fmt.Sprintf(`{"revision":%d,"version":%d}`, h.DraftRevisionID, h.LockVersion)
	send("PUT", "/api/v1/articles/big/schedule", padded(publish, maxPublicationBytes+1), 413)
	send("POST", "/api/v1/articles/big/publish", padded(publish, maxPublicationBytes+1), 413)
	if history("big").PublishedRevisionID != nil {
		t.Fatal("an oversized publish request published the article")
	}
	send("POST", "/api/v1/articles/big/publish", padded(publish, maxPublicationBytes), 204)
	send("POST", "/api/v1/articles/big/unpublish", padded(publish, maxPublicationBytes+1), 413)
	send("POST", "/api/v1/articles/big/unpublish", padded(publish, maxPublicationBytes), 204)
}
