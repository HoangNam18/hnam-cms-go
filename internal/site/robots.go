package site

import (
	"io"
	"net/http"
)

// Robots serves crawler directives using an origin validated at startup.
func Robots(origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /admin$\nDisallow: /admin/\nDisallow: /api/\n")
		if origin != "" {
			_, _ = io.WriteString(w, "Sitemap: "+origin+"/sitemap.xml\n")
		}
	}
}
