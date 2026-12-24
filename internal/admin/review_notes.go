package admin

import (
	"net/http"
	"strconv"
)

func (s *server) notes(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	revision, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || revision < 1 {
		failure(w, http.StatusBadRequest, "invalid_input")
		return
	}
	ctx, slug := r.Context(), r.PathValue("slug")
	if r.Method == http.MethodPost {
		var input struct {
			Text string `json:"text"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.store.AddReviewNote(ctx, slug, revision, token(r), input.Text); err != nil {
			storeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	list, err := s.store.ReviewNotes(ctx, slug, revision)
	if err != nil {
		storeError(w, err)
		return
	}
	respond(w, http.StatusOK, list)
}
