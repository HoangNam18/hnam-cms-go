package site

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"time"

	"hnamcms/internal/content"
)

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

type atomEntry struct {
	ID      string   `xml:"id"`
	Title   string   `xml:"title"`
	Updated string   `xml:"updated"`
	Link    atomLink `xml:"link"`
}

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Author  string      `xml:"author>name"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

// Atom serves recent public revisions under the validated site origin.
func Atom(store *content.Store, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if origin == "" {
			http.Error(w, "Public site origin is not configured.", http.StatusServiceUnavailable)
			return
		}
		articles, err := store.RecentPublished(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		id := origin + "/feed.atom"
		feed := atomFeed{ID: id, Title: "HNAM CMS", Author: "HNAM CMS", Updated: time.Unix(0, 0).UTC().Format(time.RFC3339),
			Links: []atomLink{{"self", id}, {"alternate", origin + "/"}}}
		for _, article := range articles {
			link := origin + "/articles/" + url.PathEscape(article.Slug)
			date := article.PublishedAt.UTC().Format(time.RFC3339)
			feed.Entries = append(feed.Entries, atomEntry{link, article.Title, date, atomLink{"alternate", link}})
		}
		if len(feed.Entries) != 0 {
			feed.Updated = feed.Entries[0].Updated
		}
		body, err := xml.Marshal(feed)
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
		_, _ = w.Write(append([]byte(xml.Header), body...))
	}
}
