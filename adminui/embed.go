// Package adminui embeds the compiled editor so the server needs no asset directory.
package adminui

import (
	"embed"
	"net/http"
)

//go:embed dist/index.html dist/app.js dist/app.css dist/licenses.txt
var assets embed.FS

func Register(mux *http.ServeMux) {
	register := func(path, name, media string) {
		data, err := assets.ReadFile("dist/" + name)
		if err != nil {
			panic(err)
		}
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; style-src 'self' 'unsafe-inline'")
			w.Header().Set("Content-Type", media+"; charset=utf-8")
			_, _ = w.Write(data)
		})
	}
	register("/admin", "index.html", "text/html")
	register("/admin/{$}", "index.html", "text/html")
	register("/admin/app.js", "app.js", "text/javascript")
	register("/admin/app.css", "app.css", "text/css")
	register("/admin/licenses.txt", "licenses.txt", "text/plain")
}
