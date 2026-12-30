package site

import (
	"net/http"
	"time"

	"hnamcms/internal/content"
)

func archive(store content.ArticleReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		period := r.PathValue("year")
		layout := "2006"
		years, months := 1, 0
		if month := r.PathValue("month"); month != "" {
			period += "-" + month
			layout = "2006-01"
			years, months = 0, 1
		}
		start, err := time.Parse(layout, period)
		if err != nil || start.Year() < 1 {
			http.NotFound(w, r)
			return
		}
		articles, err := store.ListPublishedBetween(r.Context(), start, start.AddDate(years, months, 0))
		if err != nil {
			serverError(w, err)
			return
		}
		render(w, pageData{Title: "Lưu trữ · " + period, Articles: articles})
	}
}
