package content

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed editorial.sql
var editorialSchema string

//go:embed list.sql
var listSQL string

type Block struct {
	Kind     string `json:"kind"`
	Runs     []Run  `json:"runs"`
	Language string `json:"language,omitempty"`
	Level    *int   `json:"level,omitempty"`
}

type Run struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold"`
	Href   string `json:"href"`
	Italic bool   `json:"italic,omitempty"`
	Code   bool   `json:"code,omitempty"`
}

type Draft struct {
	Title           string  `json:"title"`
	Body            string  `json:"body"`
	Blocks          []Block `json:"blocks"`
	MetaDescription *string `json:"meta_description,omitempty"`
}

// Absolute links are limited to HTTP(S) URLs without credentials.
var linkPattern = regexp.MustCompile(`^https?://[a-zA-Z0-9.-]+(:[0-9]{1,5})?([/?#][^[:space:][:cntrl:]<>"\\]*)?$`)

func validLink(href string) bool {
	if href == "" {
		return true
	}
	if len(href) > 2048 || strings.ContainsAny(href, `<>"\\`) || strings.ContainsFunc(href, func(char rune) bool {
		return unicode.IsSpace(char) || unicode.IsControl(char)
	}) {
		return false
	}
	if strings.HasPrefix(href, "/") {
		return !strings.HasPrefix(href, "//")
	}
	return linkPattern.MatchString(href)
}

const maxCodeBytes = 64 << 10

var codeLanguage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+-]{0,31}$`)

func (d *Draft) validate() error {
	if d.MetaDescription != nil {
		description := strings.TrimSpace(*d.MetaDescription)
		if !utf8.ValidString(description) || utf8.RuneCountInString(description) > 160 || strings.ContainsRune(description, 0) {
			return ErrInvalid
		}
		d.MetaDescription = &description
	}
	if d.Blocks != nil {
		var plain strings.Builder
		for i, block := range d.Blocks {
			if block.Runs == nil || (block.Kind != "code" && block.Language != "") {
				return ErrInvalid
			}
			if block.Level != nil && (block.Kind != "heading" || (*block.Level != 2 && *block.Level != 3)) {
				return ErrInvalid
			}
			switch block.Kind {
			case "paragraph", "heading", "bullet", "blockquote", "ordered":
			case "divider":
				if len(block.Runs) != 0 {
					return ErrInvalid
				}
			case "code":
				if len(block.Runs) > 1 || (block.Language != "" && !codeLanguage.MatchString(block.Language)) {
					return ErrInvalid
				}
				for _, run := range block.Runs {
					if len(run.Text) > maxCodeBytes || run.Bold || run.Italic || run.Code || run.Href != "" {
						return ErrInvalid
					}
				}
			default:
				return ErrInvalid
			}
			if i > 0 {
				plain.WriteByte('\n')
			}
			for _, run := range block.Runs {
				if run.Text == "" || strings.ContainsRune(run.Text, 0) || !validLink(run.Href) {
					return ErrInvalid
				}
				plain.WriteString(run.Text)
			}
		}
		if plain.String() != d.Body {
			return ErrInvalid
		}
	}
	title, err := validateText(d.Title, d.Body)
	d.Title = title
	return err
}

func decodeBlocks(raw *string) ([]Block, error) {
	if raw == nil {
		return nil, nil
	}
	var blocks []Block
	if err := json.Unmarshal([]byte(*raw), &blocks); err != nil {
		return nil, err
	}
	return blocks, nil
}

type Item struct {
	Slug      string  `json:"slug"`
	Title     string  `json:"title"`
	Revision  int64   `json:"revision"`
	CreatedAt *int64  `json:"created_at"`
	Author    *string `json:"author"`
	State     string  `json:"state"`
}

type Listing struct {
	Items []Item `json:"items"`
	Total int    `json:"total"`
}

func (s *Store) ListDrafts(ctx context.Context, state, query string, page int) (Listing, error) {
	result := Listing{Items: []Item{}}
	if page < 1 || page > 1000000 || len(query) > 1024 || (state != "" && state != "draft" && state != "published" && state != "modified") {
		return result, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, listSQL, state, strings.TrimSpace(query), (page-1)*10)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item Item
		if err := rows.Scan(&item.Slug, &item.Title, &item.Revision, &item.CreatedAt, &item.Author, &item.State, &result.Total); err != nil {
			return result, err
		}
		if item.State == "" {
			continue
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (s *Store) Preview(ctx context.Context, slug string, revision int64) (Article, error) {
	var article Article
	var raw *string
	err := s.db.QueryRowContext(ctx, `SELECT r.title, r.body, r.blocks, d.description FROM article_revisions r
    JOIN articles a ON a.id=r.article_id LEFT JOIN revision_descriptions d ON d.revision_id=r.id WHERE a.slug=? AND r.id=?`,
		slug, revision).Scan(&article.Title, &article.Body, &raw, &article.MetaDescription)
	if errors.Is(err, sql.ErrNoRows) {
		return Article{}, ErrNotFound
	}
	if err != nil {
		return Article{}, err
	}
	article.Blocks, err = decodeBlocks(raw)
	return article, err
}
