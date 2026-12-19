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

func New(store *content.Store) http.Handler {
	mux := http.NewServeMux()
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
	return mux
}

// A live article always wins over a redirect from the same slug. The response
// keeps Cache-Control: no-store so a removed or changed mapping takes effect.
func redirectOrNotFound(w http.ResponseWriter, r *http.Request, store *content.Store) {
	target, err := store.ResolveRedirect(r.Context(), r.PathValue("slug"))
	if errors.Is(err, content.ErrNotFound) {
		http.NotFound(w, r)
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
