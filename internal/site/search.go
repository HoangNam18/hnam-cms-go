package site

import (
	"bytes"
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"hnamcms/internal/content"
)

//go:embed search.html
var searchHTML string

var searchTemplate = template.Must(template.New("search.html").Parse(searchHTML))

type searchPage struct {
	Query   string
	Results []content.ArticleSummary
}

// WithSearch mounts the public search endpoint alongside the existing router.
func WithSearch(store *content.Store, next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		values, err := url.ParseQuery(r.URL.RawQuery)
		term := strings.TrimSpace(values.Get("q"))
		if err != nil || !utf8.ValidString(term) || utf8.RuneCountInString(term) > 120 {
			http.Error(w, "Invalid search query.", http.StatusBadRequest)
			return
		}
		data := searchPage{Query: term}
		if term != "" {
			data.Results, err = store.SearchPublished(r.Context(), term)
			if err != nil {
				serverError(w, err)
				return
			}
		}
		var html bytes.Buffer
		if err := searchTemplate.Execute(&html, data); err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = html.WriteTo(w)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			mux.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
