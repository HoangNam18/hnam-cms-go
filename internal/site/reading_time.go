package site

import "strings"

// Body is the validated plain text of the blocks, including line breaks between
// blocks but no extra spaces between runs of the same word.
func readingMinutes(body string) int {
	const wordsPerMinute = 200
	words := 0
	for range strings.FieldsSeq(body) {
		words++
	}
	return (words + wordsPerMinute - 1) / wordsPerMinute
}

func (data pageData) ReadingMinutes() int {
	if data.Article == nil {
		return 0
	}
	return readingMinutes(data.Article.Body)
}
