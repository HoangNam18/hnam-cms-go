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
	"hnamcms/internal/telemetry"
)

//go:embed page.html
var pages embed.FS

//go:embed not-found.html
var notFoundPage string

var pageFunctions = template.FuncMap{
	"startsList":     func(b []content.Block, i int) bool { return i == 0 || b[i-1].Kind != b[i].Kind },
	"endsList":       func(b []content.Block, i int) bool { return i == len(b)-1 || b[i+1].Kind != b[i].Kind },
	"headingOutline": headingOutline,
	"isHeading3":     func(b content.Block) bool { return b.Level != nil && *b.Level == 3 },
}

var page = template.Must(template.New("page.html").Funcs(pageFunctions).ParseFS(pages, "page.html"))

type pageData struct {
	pagination

	Preview      bool
	Title        string
	Articles     []content.ArticleSummary
	Article      *content.Article
	CanonicalURL string
}

type publicStore interface {
	content.ArticleReader
	ListPublishedIndex(context.Context, int, int) ([]content.ArticleSummary, error)
	ListPublishedBetween(context.Context, time.Time, time.Time) ([]content.ArticleSummary, error)
	CheckReady(context.Context) error
}

func New(store publicStore) http.Handler {
	return newHandler(store, "", true)
}

func NewWithOrigin(store publicStore, origin string) (http.Handler, error) {
	return NewWithPublicTemplate(store, origin, page)
}

func NewWithPublicTemplate(store publicStore, origin string, publicPage *template.Template) (http.Handler, error) {
	if origin != "" {
		if err := ValidateOrigin(origin); err != nil {
			return nil, err
		}
	}
	handler := newHandler(store, origin, false)
	if publicPage == page {
		return handler, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(templateResponseWriter{ResponseWriter: w, page: publicPage}, r)
	}), nil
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
		number, ok := parsePublicPage(r.URL.Query().Get("page"))
		if !ok {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Invalid page number.", http.StatusBadRequest)
			return
		}
		articles, err := store.ListPublishedIndex(r.Context(), publicPageSize+1, (number-1)*publicPageSize)
		if err != nil {
			serverError(w, err)
			return
		}
		data := pageData{Title: "Bài viết", Articles: articles}
		if number > 1 {
			if len(articles) == 0 {
				w.Header().Set("Cache-Control", "no-store")
				http.NotFound(w, r)
				return
			}
			data.PreviousPage = number - 1
		}
		if len(articles) > publicPageSize {
			data.Articles = articles[:publicPageSize]
			if number < maxPublicPage {
				data.NextPage = number + 1
			}
		}
		render(w, data)
	})
	mux.HandleFunc("GET /archive/{year}", archive(store))
	mux.HandleFunc("GET /archive/{year}/{month}", archive(store))
	mux.HandleFunc("GET /articles/{slug}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		article, err := store.GetPublished(r.Context(), r.PathValue("slug"))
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
		render(w, pageData{Title: article.Title, Article: &article, CanonicalURL: publicArticleURL(r, article.Slug)})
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

func render(w http.ResponseWriter, data pageData) {
	if !data.Preview {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	}
	var html bytes.Buffer
	publicPage := page
	if override, ok := w.(templateResponseWriter); ok {
		publicPage = override.page
	}
	if err := publicPage.Execute(&html, data); err != nil {
		serverError(w, err)
		return
	}
	if data.Preview {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", htmlETag(html.Bytes()))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = html.WriteTo(w)
}

func serverError(w http.ResponseWriter, err error) {
	telemetry.SQLiteError(err)
	log.Printf("serve page: %v", err)
	http.Error(w, "Không thể tải trang.", http.StatusInternalServerError)
}

func Preview(w http.ResponseWriter, article content.Article) {
	render(w, pageData{Title: article.Title, Article: &article, Preview: true})
}
