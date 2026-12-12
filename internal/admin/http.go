package admin

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"hnamcms/internal/content"
)

const cookieName = "hnam_session"

type attempts struct {
	until time.Time
	count int
}

type server struct {
	store     *content.Store
	origins   []string
	secure    bool
	hashSlots chan struct{}
	mu        sync.Mutex
	attempts  map[string]attempts
}

func New(store *content.Store, public http.Handler, origin string, listener net.Addr) (http.Handler, error) {
	server := &server{store: store, hashSlots: make(chan struct{}, 2), attempts: make(map[string]attempts)}
	if origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.User != nil || parsed.Hostname() == "" ||
			parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
			(parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopback(parsed.Hostname()))) ||
			origin != parsed.Scheme+"://"+parsed.Host {
			return nil, errors.New("origin must be an HTTPS origin or an HTTP loopback origin with no trailing slash")
		}
		server.origins = []string{origin}
		server.secure = parsed.Scheme == "https"
	} else if host, port, err := net.SplitHostPort(listener.String()); err == nil && loopback(host) {
		server.origins = []string{"http://" + listener.String(), "http://localhost:" + port}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", server.login)
	mux.HandleFunc("POST /api/v1/auth/logout", server.logout)
	mux.HandleFunc("GET /api/v1/auth/me", server.me)
	mux.HandleFunc("POST /api/v1/articles", server.create)
	mux.HandleFunc("GET /api/v1/articles/{slug}", server.history)
	mux.HandleFunc("GET /api/v1/articles/{slug}/revisions", server.history)
	mux.HandleFunc("PUT /api/v1/articles/{slug}/draft", server.edit)
	mux.HandleFunc("POST /api/v1/articles/{slug}/publish", server.publish)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			public.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != "GET" && r.Method != "HEAD" && !server.sameOrigin(r) {
			failure(w, http.StatusForbidden, "origin_forbidden")
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func (s *server) sameOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		return false
	}
	for _, allowed := range s.origins {
		if origins[0] == allowed {
			return true
		}
	}
	return false
}

func (s *server) reserveAttempt(remote string, now time.Time) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.attempts[host]
	if !now.Before(entry.until) {
		if len(s.attempts) >= 4096 {
			for key, attempt := range s.attempts {
				if !now.Before(attempt.until) {
					delete(s.attempts, key)
				}
			}
			if len(s.attempts) >= 4096 {
				return false
			}
		}
		entry = attempts{until: now.Add(time.Minute)}
	}
	if entry.count >= 5 {
		return false
	}
	entry.count++
	s.attempts[host] = entry
	return true
}

func token(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *server) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/api/v1", HttpOnly: true,
		Secure: s.secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string
		Password string
	}
	if !decode(w, r, &input) {
		return
	}
	if !s.reserveAttempt(r.RemoteAddr, time.Now()) {
		w.Header().Set("Retry-After", "60")
		failure(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		failure(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	user, session, err := s.store.Login(r.Context(), input.Username, input.Password, token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	s.setCookie(w, session, content.SessionSeconds)
	respond(w, http.StatusOK, user)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Logout(r.Context(), token(r)); err != nil {
		storeError(w, err)
		return
	}
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	user, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusOK, user)
}

func (s *server) authorized(w http.ResponseWriter, r *http.Request) bool {
	_, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return false
	}
	return true
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	var input struct {
		Slug  string
		Title string
		Body  string
	}
	if !decode(w, r, &input) {
		return
	}
	if err := s.store.CreateDraft(r.Context(), input.Slug, input.Title, input.Body); err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusCreated, map[string]string{"slug": input.Slug})
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	history, err := s.store.GetHistory(r.Context(), r.PathValue("slug"))
	if err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusOK, history)
}

func (s *server) edit(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	var input struct {
		Title   string
		Body    string
		Version int64
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Version < 1 {
		failure(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if err := s.store.SaveDraft(r.Context(), r.PathValue("slug"), input.Title, input.Body, input.Version); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) publish(w http.ResponseWriter, r *http.Request) {
	user, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	if user.Role == "editor" {
		storeError(w, content.ErrForbidden)
		return
	}
	var input struct {
		Revision int64
		Version  int64
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Revision < 1 || input.Version < 1 {
		failure(w, http.StatusBadRequest, "invalid_input")
		return
	}
	target := content.Publication{RevisionID: input.Revision, LockVersion: input.Version}
	if err := s.store.PublishAs(r.Context(), r.PathValue("slug"), target, token(r)); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decode(w http.ResponseWriter, r *http.Request, input any) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		failure(w, http.StatusUnsupportedMediaType, "json_required")
		return false
	}
	limit := int64(7 << 20)
	if r.URL.Path == "/api/v1/auth/login" {
		limit = 8 << 10
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if err := d.Decode(input); err != nil || d.Decode(new(any)) != io.EOF {
		failure(w, http.StatusBadRequest, "invalid_input")
		return false
	}
	return true
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func failure(w http.ResponseWriter, status int, code string) {
	respond(w, status, map[string]string{"error": code})
}

func storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, content.ErrUnauthorized):
		failure(w, http.StatusUnauthorized, "authentication_required")
	case errors.Is(err, content.ErrForbidden):
		failure(w, http.StatusForbidden, "permission_denied")
	case errors.Is(err, content.ErrNotFound):
		failure(w, http.StatusNotFound, "not_found")
	case errors.Is(err, content.ErrConflict), errors.Is(err, content.ErrDuplicate):
		failure(w, http.StatusConflict, "conflict")
	case errors.Is(err, content.ErrInvalid):
		failure(w, http.StatusBadRequest, "invalid_input")
	default:
		log.Printf("admin store: %v", err)
		failure(w, http.StatusInternalServerError, "internal_error")
	}
}
