package site

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"time"

	"hnamcms/internal/content"
)

type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	GUID    string `xml:"guid"`
	PubDate string `xml:"pubDate"`
}

func rssHandler(store content.ArticleReader, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		articles, err := store.ListPublished(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}

		channel := rssChannel{
			Title:       "Bài viết",
			Link:        origin + "/",
			Description: "Bài viết đã xuất bản",
		}
		for _, article := range articles {
			link := origin + "/articles/" + url.PathEscape(article.Slug)
			channel.Items = append(channel.Items, rssItem{
				Title:   article.Title,
				Link:    link,
				GUID:    link,
				PubDate: article.PublishedAt.UTC().Format(time.RFC1123Z),
			})
		}

		data, err := xml.Marshal(rssDocument{Version: "2.0", Channel: channel})
		if err != nil {
			serverError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(append([]byte(xml.Header), data...))
	}
}
