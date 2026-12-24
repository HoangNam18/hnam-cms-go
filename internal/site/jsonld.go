package site

import (
	"encoding/json"
	"html/template"
	"time"
)

type articleMetadata struct {
	Context       string `json:"@context"`
	Type          string `json:"@type"`
	Headline      string `json:"headline"`
	DatePublished string `json:"datePublished"`
	URL           string `json:"url"`
}

func (data pageData) ArticleJSONLD() (template.JS, error) {
	value, err := json.Marshal(articleMetadata{
		Context:       "https://schema.org",
		Type:          "Article",
		Headline:      data.Article.Title,
		DatePublished: data.Article.PublishedAt.UTC().Format(time.RFC3339),
		URL:           data.CanonicalURL,
	})
	// json.Marshal escapes HTML delimiters before this reaches the script element.
	return template.JS(value), err
}
