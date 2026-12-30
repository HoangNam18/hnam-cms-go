package site

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
)

func htmlETag(html []byte) string {
	return fmt.Sprintf(`W/"%x"`, sha256.Sum256(html))
}

func weakMatch(value, tag string) bool {
	value = strings.Trim(value, " \t")
	if value == "*" {
		return true
	}
	tag = strings.TrimPrefix(tag, "W/")
	matched := false
	for value != "" {
		value = strings.TrimLeft(value, " \t,")
		if value == "" {
			break
		}
		opaque := strings.TrimPrefix(value, "W/")
		if !strings.HasPrefix(opaque, `"`) {
			return false
		}
		end := strings.IndexByte(opaque[1:], '"')
		if end < 0 {
			return false
		}
		end += 2
		matched = matched || opaque[:end] == tag
		value = strings.TrimLeft(opaque[end:], " \t")
		if value != "" && value[0] != ',' {
			return false
		}
	}
	return matched
}

// ConditionalPages applies If-None-Match to public pages that emit an ETag.
func ConditionalPages(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("If-None-Match")
		if len(values) != 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			w = &conditionalWriter{ResponseWriter: w, validators: strings.Join(values, ",")}
		}
		next.ServeHTTP(w, r)
	})
}

type conditionalWriter struct {
	http.ResponseWriter
	validators  string
	wroteHeader bool
	notModified bool
}

func (w *conditionalWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	tag := w.Header().Get("ETag")
	if status == http.StatusOK && tag != "" && weakMatch(w.validators, tag) {
		w.notModified = true
		w.Header().Del("Content-Length")
		w.Header().Del("Content-Type")
		status = http.StatusNotModified
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *conditionalWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if w.notModified {
		return len(p), nil
	}
	return w.ResponseWriter.Write(p)
}
