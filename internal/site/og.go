package site

import "strings"

func (data pageData) Description() string {
	if data.Article == nil {
		return ""
	}
	text := []rune(strings.Join(strings.Fields(data.Article.Body), " "))
	if len(text) <= 160 {
		return string(text)
	}
	return strings.TrimSpace(string(text[:159])) + "…"
}
