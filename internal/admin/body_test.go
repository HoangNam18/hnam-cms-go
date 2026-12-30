package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// endless is a request body that never ends and counts the bytes read.
type endless struct{ read int64 }

func (e *endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	if e.read == 0 && len(p) > 0 {
		p[0] = '{'
	}
	e.read += int64(len(p))
	return len(p), nil
}

func (e *endless) Close() error { return nil }

func padded(body string, size int) string {
	return body + strings.Repeat(" ", size-len(body))
}

func TestDecodeEnforcesBodyLimit(t *testing.T) {
	const limit = 64
	const valid = `{"revision":1,"version":2}`
	cases := []struct {
		name   string
		kind   string
		body   string
		status int
		code   string
	}{
		{name: "small", kind: "application/json", body: valid, status: http.StatusOK},
		{name: "exactly the limit", kind: "application/json; charset=utf-8", body: padded(valid, limit), status: http.StatusOK},
		{name: "one byte over", kind: "application/json", body: padded(valid, limit+1), status: http.StatusRequestEntityTooLarge, code: "payload_too_large"},
		{name: "object over the limit", kind: "application/json", body: `{"revision":1,"version":` + strings.Repeat("1", limit) + `}`, status: http.StatusRequestEntityTooLarge, code: "payload_too_large"},
		{name: "trailing data over the limit", kind: "application/json", body: valid + strings.Repeat(" ", limit) + "{}", status: http.StatusRequestEntityTooLarge, code: "payload_too_large"},
		{name: "trailing data within the limit", kind: "application/json", body: valid + "{}", status: http.StatusBadRequest, code: "invalid_input"},
		{name: "unknown field", kind: "application/json", body: `{"other":1}`, status: http.StatusBadRequest, code: "invalid_input"},
		{name: "not JSON", kind: "application/json", body: "revision=1", status: http.StatusBadRequest, code: "invalid_input"},
		{name: "wrong content type", kind: "text/plain", body: valid, status: http.StatusUnsupportedMediaType, code: "json_required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/v1/articles/demo/publish", strings.NewReader(c.body))
			r.Header.Set("Content-Type", c.kind)
			w := httptest.NewRecorder()
			var input struct{ Revision, Version int64 }
			ok := decodeLimited(w, r, limit, &input)
			if c.status == http.StatusOK {
				if !ok || input.Revision != 1 || input.Version != 2 {
					t.Fatalf("decode = %v, %+v, response %d %s", ok, input, w.Code, w.Body)
				}
				return
			}
			if ok || w.Code != c.status {
				t.Fatalf("decode = %v with %d %s, want %d", ok, w.Code, w.Body, c.status)
			}
			var answer map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || answer["error"] != c.code ||
				w.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("response %q (%s), want error %q", w.Body, w.Header().Get("Content-Type"), c.code)
			}
		})
	}
}

func TestDecodeStopsReadingOversizedBodies(t *testing.T) {
	const limit = 1 << 10
	for _, declared := range []int64{-1, limit + 1, 1 << 40} {
		body := &endless{}
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.Body, r.ContentLength = body, declared
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var input struct{ Username, Password string }
		if decodeLimited(w, r, limit, &input) || w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("Content-Length %d: got %d %s", declared, w.Code, w.Body)
		}
		if declared > limit && body.read != 0 {
			t.Errorf("Content-Length %d: read %d bytes of a body declared too large", declared, body.read)
		}
		if body.read > limit+1 {
			t.Errorf("Content-Length %d: read %d bytes past a %d byte limit", declared, body.read, limit)
		}
	}
}
