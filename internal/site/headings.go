package site

import (
	"strconv"
	"strings"

	"hnamcms/internal/content"
)

type headingLink struct {
	ID    string
	Title string
}

type articleOutline struct {
	IDs   map[int]string
	Links []headingLink
}

func headingOutline(blocks []content.Block) articleOutline {
	outline := articleOutline{IDs: make(map[int]string)}
	used := make(map[string]bool)
	next := make(map[string]int)
	for index, block := range blocks {
		if block.Kind != "heading" {
			continue
		}
		var text strings.Builder
		for _, run := range block.Runs {
			text.WriteString(run.Text)
		}
		title := strings.TrimSpace(text.String())
		parts := strings.FieldsFunc(title, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
		})
		base := strings.ToLower(strings.Join(parts, "-"))
		if len(base) > 80 {
			base = strings.TrimRight(base[:80], "-")
		}
		if base == "" {
			base = "section"
		}
		id := base
		for used[id] {
			next[base] = max(next[base]+1, 2)
			id = base + "-" + strconv.Itoa(next[base])
		}
		used[id] = true
		outline.IDs[index] = id
		if title != "" {
			outline.Links = append(outline.Links, headingLink{ID: id, Title: title})
		}
	}
	return outline
}
