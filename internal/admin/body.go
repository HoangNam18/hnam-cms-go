package admin

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

// Request body limits for the JSON endpoints, in bytes. An article body holds
// up to content.MaxBodyBytes of text, and JSON escaping and the optional
// blocks, which repeat that text, make the request larger.
const (
	maxLoginBytes       = 8 << 10
	maxArticleBytes     = 7 << 20
	maxPublicationBytes = 4 << 10
)

// decode uses the smaller limit for commands that only carry revision metadata.
func decode(w http.ResponseWriter, r *http.Request, input any) bool {
	return decodeLimited(w, r, maxPublicationBytes, input)
}

// decodeLimited reads exactly one JSON object of at most limit bytes into input. It
// answers 415 for another content type and 413 for a larger body, without
// reading past the limit, and 400 for any other invalid body.
func decodeLimited(w http.ResponseWriter, r *http.Request, limit int64, input any) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		failure(w, http.StatusUnsupportedMediaType, "json_required")
		return false
	}
	if r.ContentLength > limit {
		failure(w, http.StatusRequestEntityTooLarge, "payload_too_large")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	err = d.Decode(input)
	if err == nil {
		switch err = d.Decode(new(any)); err {
		case io.EOF:
			return true
		case nil:
			err = errors.New("more than one JSON value")
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		failure(w, http.StatusRequestEntityTooLarge, "payload_too_large")
	} else {
		failure(w, http.StatusBadRequest, "invalid_input")
	}
	return false
}
