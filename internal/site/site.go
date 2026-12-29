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

//go:embed not-found.html
var notFoundPage string

var page = template.Must(template.New("page.html").Funcs(template.FuncMap{
	"startsList": func(b []content.Block, i int) bool { return i == 0 || b[i-1].Kind != "bullet" },
	"endsList":   func(b []content.Block, i int) bool { return i == len(b)-1 || b[i+1].Kind != "bullet" },
}).ParseFS(pages, "page.html"))

type pageData struct {
	Preview  bool
	Title    string
	Articles []content.ArticleSummary
	Article  *content.Article
}

type publicStore interface {
	content.ArticleReader
	ResolveRedirect(context.Context, string) (string, error)
	CheckReady(context.Context) error
}

func New(store publicStore) http.Handler {
	return newHandler(store, "", true)
}

func NewWithOrigin(store publicStore, origin string) (http.Handler, error) {
	if origin != "" {
		if err := ValidateOrigin(origin); err != nil {
			return nil, err
		}
	}
	return newHandler(store, origin, false), nil
}

func newHandler(store publicStore, origin string, allowRequestHost bool) http.Handler {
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
			redirectOrNotFound(w, r, store)
			return
		}
		if err != nil {
			serverError(w, err)
			return
		}
		render(w, pageData{Title: article.Title, Article: &article})
	})
	mux.HandleFunc("GET /sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		canonicalOrigin, ok := resolveSitemapOrigin(origin, allowRequestHost, r)
		if !ok {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.Error(w, "Public site origin is not configured.", http.StatusServiceUnavailable)
			return
		}
		articles, err := store.ListPublished(r.Context())
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			serverError(w, err)
			return
		}
		body, err := RenderSitemap(canonicalOrigin, articles)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			serverError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(body)
	})
	return mux
}

// A live article always wins over a redirect from the same slug. The response
// keeps Cache-Control: no-store so a removed or changed mapping takes effect.
func redirectOrNotFound(w http.ResponseWriter, r *http.Request, store publicStore) {
	target, err := store.ResolveRedirect(r.Context(), r.PathValue("slug"))
	if errors.Is(err, content.ErrNotFound) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(notFoundPage))
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, "/articles/"+target, http.StatusMovedPermanently)
}

func render(w http.ResponseWriter, data pageData) {
	var html bytes.Buffer
	if err := page.Execute(&html, data); err != nil {
		serverError(w, err)
		return
	}
	if data.Preview {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = html.WriteTo(w)
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("serve page: %v", err)
	http.Error(w, "Không thể tải trang.", http.StatusInternalServerError)
}

func Preview(w http.ResponseWriter, article content.Article) {
	render(w, pageData{Title: article.Title, Article: &article, Preview: true})
}
