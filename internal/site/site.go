package site

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"log"
	"net/http"

	"hnamcms/internal/content"
	"hnamcms/internal/telemetry"
)

//go:embed page.html
var pages embed.FS

var pageFunctions = template.FuncMap{
	"startsList":     func(b []content.Block, i int) bool { return i == 0 || b[i-1].Kind != b[i].Kind },
	"endsList":       func(b []content.Block, i int) bool { return i == len(b)-1 || b[i+1].Kind != b[i].Kind },
	"headingOutline": headingOutline,
	"isHeading3":     func(b content.Block) bool { return b.Level != nil && *b.Level == 3 },
}

var page = template.Must(template.New("page.html").Funcs(pageFunctions).ParseFS(pages, "page.html"))

type pageData struct {
	Preview  bool
	Title    string
	Articles []content.ArticleSummary
	Article  *content.Article
}

func New(store *content.Store) http.Handler {
	return newHandler(store, "", true, page)
}

func NewWithOrigin(store *content.Store, origin string) (http.Handler, error) {
	return NewWithPublicTemplate(store, origin, page)
}

func NewWithPublicTemplate(store *content.Store, origin string, publicPage *template.Template) (http.Handler, error) {
	if origin != "" {
		if err := ValidateOrigin(origin); err != nil {
			return nil, err
		}
	}
	return newHandler(store, origin, false, publicPage), nil
}

func newHandler(store *content.Store, origin string, allowRequestHost bool, publicPage *template.Template) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		articles, err := store.ListPublished(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		renderPage(w, pageData{Title: "Bài viết", Articles: articles}, publicPage)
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
		renderPage(w, pageData{Title: article.Title, Article: &article}, publicPage)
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
	renderPage(w, data, page)
}

func renderPage(w http.ResponseWriter, data pageData, publicPage *template.Template) {
	if !data.Preview {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'self'")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	}
	var html bytes.Buffer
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
