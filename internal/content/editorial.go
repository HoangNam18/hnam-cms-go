package content

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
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
	Title  string  `json:"title"`
	Body   string  `json:"body"`
	Blocks []Block `json:"blocks"`
}

// Accept absolute HTTP(S) links only. No credentials, control characters or HTML.
var linkPattern = regexp.MustCompile(`^https?://[a-zA-Z0-9.-]+(:[0-9]{1,5})?([/?#][^[:space:][:cntrl:]<>"\\]*)?$`)

const maxCodeBytes = 64 << 10

var codeLanguage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+-]{0,31}$`)

func (d *Draft) validate() error {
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
				if run.Text == "" || strings.ContainsRune(run.Text, 0) || (run.Href != "" && (!linkPattern.MatchString(run.Href) || len(run.Href) > 2048)) {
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
	err := s.db.QueryRowContext(ctx, `SELECT r.title, r.body, r.blocks FROM article_revisions r
    JOIN articles a ON a.id=r.article_id WHERE a.slug=? AND r.id=?`, slug, revision).Scan(&article.Title, &article.Body, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Article{}, ErrNotFound
	}
	if err != nil {
		return Article{}, err
	}
	article.Blocks, err = decodeBlocks(raw)
	return article, err
}
