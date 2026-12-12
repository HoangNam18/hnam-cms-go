package site

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"log"
	"net/http"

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
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		articles, err := store.ListPublished(r.Context())
		if err != nil {
			serverError(w, r, err)
			return
		}
		render(w, r, pageData{Title: "Bài viết", Articles: articles})
	})
	mux.HandleFunc("GET /articles/{slug}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		article, err := store.GetPublished(r.Context(), r.PathValue("slug"))
		if errors.Is(err, content.ErrNotFound) {
			notFound(w, r)
			return
		}
		if err != nil {
			serverError(w, r, err)
			return
		}
		render(w, r, pageData{Title: article.Title, Article: &article})
	})
	return mux
}

func render(w http.ResponseWriter, r *http.Request, data pageData) {
	var html bytes.Buffer
	if err := page.Execute(&html, data); err != nil {
		serverError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = html.WriteTo(w)
}

func notFound(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Del("Content-Length")
	header.Set("Content-Type", "text/plain; charset=utf-8")
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte("404 page not found\n"))
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("phục vụ trang: %v", err)
	header := w.Header()
	header.Del("Content-Length")
	header.Set("Content-Type", "text/plain; charset=utf-8")
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusInternalServerError)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte("Không thể tải trang.\n"))
}
