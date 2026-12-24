package site

import (
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"os"
)

// LoadPublicTemplate reads an operator-owned override once at startup.
func LoadPublicTemplate(directory string) (*template.Template, error) {
	if directory == "" {
		return page, nil
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, fmt.Errorf("open public template directory: %w", err)
	}
	defer root.Close()
	const name = "page.html"
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return page, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect public template %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("public template %s must be a regular file", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open public template %s: %w", name, err)
	}
	defer file.Close()
	const maxSize = 256 << 10
	body, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("read public template %s: %w", name, err)
	}
	if len(body) > maxSize {
		return nil, fmt.Errorf("public template %s exceeds 256 KiB", name)
	}
	override, err := template.New(name).Funcs(pageFunctions).Parse(string(body))
	if err != nil {
		return nil, fmt.Errorf("parse public template %s: %w", name, err)
	}
	return override, nil
}

type templateResponseWriter struct {
	http.ResponseWriter
	page *template.Template
}

func (w templateResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
