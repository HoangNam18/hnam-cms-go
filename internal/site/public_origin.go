package site

import (
	"context"
	"net/http"
	"net/url"
)

type originContextKey struct{}

// WithPublicOrigin passes a validated server origin to the public router.
func WithPublicOrigin(next http.Handler, validatedOrigin string) http.Handler {
	if validatedOrigin == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), originContextKey{}, validatedOrigin)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func publicOrigin(r *http.Request) string {
	origin, _ := r.Context().Value(originContextKey{}).(string)
	return origin
}

func publicArticleURL(r *http.Request, slug string) string {
	if origin := publicOrigin(r); origin != "" {
		return origin + "/articles/" + url.PathEscape(slug)
	}
	return ""
}
