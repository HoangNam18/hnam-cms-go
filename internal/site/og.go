package site

import "strings"

func (data pageData) Description() string {
	if data.Article == nil {
		return ""
	}
	if data.Article.MetaDescription != nil {
		return *data.Article.MetaDescription
	}
	text := []rune(strings.Join(strings.Fields(data.Article.Body), " "))
	if len(text) <= 160 {
		return string(text)
	}
	return strings.TrimSpace(string(text[:159])) + "…"
}
