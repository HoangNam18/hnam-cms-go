package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"hnamcms/adminui"
	"hnamcms/internal/content"
	"hnamcms/internal/site"
	"hnamcms/internal/telemetry"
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
	proxies   []netip.Prefix
}

func New(store *content.Store, public http.Handler, origin string, listener net.Addr) (http.Handler, error) {
	return NewWithTrustedProxies(store, public, origin, listener, nil)
}

func NewWithTrustedProxies(store *content.Store, public http.Handler, origin string, listener net.Addr, proxies []netip.Prefix) (http.Handler, error) {
	public = site.ConditionalPages(public)
	server := &server{store: store, hashSlots: make(chan struct{}, 2), attempts: make(map[string]attempts), proxies: proxies}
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
	adminui.Register(mux)
	var publicOrigin string
	if len(server.origins) != 0 {
		publicOrigin = server.origins[0]
	}
	mux.HandleFunc("GET /robots.txt", site.Robots(publicOrigin))
	mux.HandleFunc("GET /api/v1/articles", server.list)
	mux.HandleFunc("GET /api/v1/articles/{slug}/preview/{id}", server.preview)
	mux.HandleFunc("POST /api/v1/auth/login", server.login)
	var atomOrigin string
	if len(server.origins) != 0 {
		atomOrigin = server.origins[0]
	}
	mux.HandleFunc("GET /feed.atom", site.Atom(store, atomOrigin))
	mux.HandleFunc("POST /api/v1/auth/logout", server.logout)
	mux.HandleFunc("GET /api/v1/auth/me", server.me)
	mux.HandleFunc("POST /api/v1/articles", server.create)
	mux.HandleFunc("GET /api/v1/articles/{slug}", server.history)
	mux.HandleFunc("GET /api/v1/articles/{slug}/revisions", server.history)
	mux.HandleFunc("GET /api/v1/articles/{slug}/revisions/{id}/notes", server.notes)
	mux.HandleFunc("POST /api/v1/articles/{slug}/revisions/{id}/notes", server.notes)
	mux.HandleFunc("PUT /api/v1/articles/{slug}/draft", server.edit)
	mux.HandleFunc("PUT /api/v1/articles/{slug}/featured", server.featured)
	mux.HandleFunc("POST /api/v1/articles/{slug}/duplicate", server.duplicate)
	mux.HandleFunc("GET /api/v1/articles/{slug}/schedule", server.schedule)
	mux.HandleFunc("PUT /api/v1/articles/{slug}/schedule", server.schedule)
	mux.HandleFunc("DELETE /api/v1/articles/{slug}/schedule/{id}", server.schedule)
	mux.HandleFunc("POST /api/v1/articles/{slug}/publish", server.publication(server.store.PublishAs))
	mux.HandleFunc("POST /api/v1/articles/{slug}/unpublish", server.publication(server.store.UnpublishAs))
	if len(server.origins) != 0 {
		public = site.WithPublicOrigin(public, server.origins[0])
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			mux.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/admin" && !strings.HasPrefix(r.URL.Path, "/admin/") && !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			if r.URL.Path == "/feed.atom" {
				mux.ServeHTTP(w, r)
				return
			}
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

// Reserve before checking the password so simultaneous failures share the limit.
func (s *server) reserveAttempt(host string, now time.Time) (time.Time, bool) {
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
				return time.Time{}, false
			}
		}
		entry = attempts{until: now.Add(time.Minute)}
	}
	if entry.count >= 5 {
		return time.Time{}, false
	}
	entry.count++
	s.attempts[host] = entry
	return entry.until, true
}

// A slow success must never refund a failure in the next window.
func (s *server) releaseAttempt(host string, until time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.attempts[host]
	if !ok || !entry.until.Equal(until) {
		return
	}
	entry.count--
	if entry.count == 0 {
		delete(s.attempts, host)
	} else {
		s.attempts[host] = entry
	}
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
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		failure(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	host := loginAddress(r, s.proxies)
	until, ok := s.reserveAttempt(host, time.Now())
	if !ok {
		w.Header().Set("Retry-After", "60")
		failure(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	user, session, err := s.store.Login(r.Context(), input.Username, input.Password, token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	s.releaseAttempt(host, until)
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
	user, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	var input struct {
		content.Draft
		Slug string
	}
	if !decode(w, r, &input) {
		return
	}
	if err := s.store.Create(r.Context(), input.Slug, input.Draft, &user.ID); err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusCreated, map[string]string{"slug": input.Slug})
}

func (s *server) duplicate(w http.ResponseWriter, r *http.Request) {
	user, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	var input struct {
		Slug     string `json:"slug"`
		Revision int64  `json:"revision"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Revision < 1 {
		failure(w, http.StatusBadRequest, "invalid_input")
		return
	}
	revision, err := s.store.Preview(r.Context(), r.PathValue("slug"), input.Revision)
	if err == nil {
		err = s.store.Create(r.Context(), input.Slug, content.Draft{
			Title: revision.Title, Body: revision.Body, Blocks: revision.Blocks, MetaDescription: revision.MetaDescription,
		}, &user.ID)
	}
	if err != nil {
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

func (s *server) featured(w http.ResponseWriter, r *http.Request) {
	input := struct {
		Featured *bool `json:"featured"`
	}{}
	if !decode(w, r, &input) {
		return
	}
	if input.Featured == nil {
		failure(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if err := s.store.SetFeatured(r.Context(), r.PathValue("slug"), token(r), *input.Featured); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) edit(w http.ResponseWriter, r *http.Request) {
	user, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	var input struct {
		content.Draft
		Version int64
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Version < 1 {
		failure(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if err := s.store.Edit(r.Context(), r.PathValue("slug"), input.Draft, input.Version, &user.ID); err != nil {
		storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) publication(apply func(context.Context, string, content.Publication, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		if err := apply(r.Context(), r.PathValue("slug"), target, token(r)); err != nil {
			storeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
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
	telemetry.SQLiteError(err)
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

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	query := r.URL.Query()
	page := 1
	if query.Has("page") {
		page, _ = strconv.Atoi(query.Get("page"))
	}
	result, err := s.store.ListDrafts(r.Context(), query.Get("state"), query.Get("q"), page)
	if err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *server) preview(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		storeError(w, content.ErrInvalid)
		return
	}
	article, err := s.store.Preview(r.Context(), r.PathValue("slug"), id)
	if err != nil {
		storeError(w, err)
		return
	}
	site.Preview(w, article)
}

func (s *server) schedule(w http.ResponseWriter, r *http.Request) {
	user, err := s.store.SessionUser(r.Context(), token(r))
	if err != nil {
		storeError(w, err)
		return
	}
	slug := r.PathValue("slug")
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		job, err := s.store.LatestSchedule(r.Context(), slug)
		if err != nil {
			storeError(w, err)
			return
		}
		respond(w, http.StatusOK, job)
		return
	}
	if user.Role == "editor" {
		storeError(w, content.ErrForbidden)
		return
	}
	if r.Method == http.MethodDelete {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			storeError(w, content.ErrInvalid)
			return
		}
		if err := s.store.CancelSchedule(r.Context(), slug, token(r), id); err != nil {
			storeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var input struct {
		Revision int64
		Version  int64
		RunAt    string `json:"run_at"`
	}
	if !decode(w, r, &input) {
		return
	}
	due, err := time.Parse(time.RFC3339, input.RunAt)
	if err != nil || input.Revision < 1 || input.Version < 1 {
		storeError(w, content.ErrInvalid)
		return
	}
	job, err := s.store.Schedule(r.Context(), slug, token(r), content.Publication{RevisionID: input.Revision, LockVersion: input.Version}, due)
	if err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusOK, job)
}
