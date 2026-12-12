package site

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"log"
	"net/http"
	"time"

	"hnamcms/internal/content"
)

//go:embed page.html
var pages embed.FS

var page = template.Must(template.ParseFS(pages, "page.html"))

type pageData struct {
	Title    string
	Articles []content.ArticleSummary
	Article  *content.Article
}

func New(store *content.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := store.CheckReady(ctx); err != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ready\n"))
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		articles, err := store.ListPublished(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		render(w, pageData{Title: "Bài viết", Articles: articles})
	})
	mux.HandleFunc("GET /articles/{slug}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		article, err := store.GetPublished(r.Context(), r.PathValue("slug"))
		if errors.Is(err, content.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		render(w, pageData{Title: article.Title, Article: &article})
	})
	return mux
}

func render(w http.ResponseWriter, data pageData) {
	var html bytes.Buffer
	if err := page.Execute(&html, data); err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = html.WriteTo(w)
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("phục vụ trang: %v", err)
	http.Error(w, "Không thể tải trang.", http.StatusInternalServerError)
}
