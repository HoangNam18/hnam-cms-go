package content

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const MaxBodyBytes = 1 << 20

var (
	ErrNotFound  = errors.New("không tìm thấy bài viết")
	ErrDuplicate = errors.New("slug đã được sử dụng")
	slugPattern  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

//go:embed schema.sql
var initialSchema string

type ArticleSummary struct {
	Slug        string
	Title       string
	PublishedAt time.Time
}

type Article struct {
	ArticleSummary
	Body string
}

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("cần đường dẫn tệp SQLite")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	file.RawQuery = "_busy_timeout=5000&_txlock=immediate"
	db, err := sql.Open("sqlite", file.String())
	if err != nil {
		return nil, err
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("mở cơ sở dữ liệu: %w", err)
	}
	return &Store{db: db}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, initialSchema); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("phiên bản dữ liệu %d chưa được hỗ trợ", version)
	}
	return tx.Commit()
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) CreateDraft(ctx context.Context, slug, title, body string) error {
	if len(slug) > 120 || !slugPattern.MatchString(slug) {
		return errors.New("slug cần từ 1 đến 120 ký tự gồm chữ thường ASCII, số và dấu gạch ngang giữa các từ")
	}
	title = strings.TrimSpace(title)
	if title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 200 {
		return errors.New("tiêu đề cần từ 1 đến 200 ký tự UTF-8")
	}
	if len(body) > MaxBodyBytes || !utf8.ValidString(body) || strings.TrimSpace(body) == "" {
		return errors.New("nội dung cần là văn bản UTF-8 từ 1 byte đến 1 MiB")
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO articles (slug, title, body) VALUES (?, ?, ?)
		ON CONFLICT (slug) DO NOTHING`, slug, title, body)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrDuplicate
	}
	return err
}

func (s *Store) Publish(ctx context.Context, slug string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE articles SET published_at = COALESCE(published_at, ?)
		WHERE slug = ?`, time.Now().Unix(), slug)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrNotFound
	}
	return err
}

// CheckReady verifies that the article table is readable. An empty store is ready.
func (s *Store) CheckReady(ctx context.Context) error {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM articles LIMIT 1").Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (s *Store) ListPublished(ctx context.Context) ([]ArticleSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT slug, title, published_at FROM articles
		WHERE published_at IS NOT NULL ORDER BY published_at DESC, slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []ArticleSummary
	for rows.Next() {
		var article ArticleSummary
		var publishedAt int64
		if err := rows.Scan(&article.Slug, &article.Title, &publishedAt); err != nil {
			return nil, err
		}
		article.PublishedAt = time.Unix(publishedAt, 0).UTC()
		articles = append(articles, article)
	}
	return articles, rows.Err()
}

func (s *Store) GetPublished(ctx context.Context, slug string) (Article, error) {
	var article Article
	var publishedAt int64
	err := s.db.QueryRowContext(ctx, `
		SELECT slug, title, body, published_at FROM articles
		WHERE slug = ? AND published_at IS NOT NULL`, slug).
		Scan(&article.Slug, &article.Title, &article.Body, &publishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Article{}, ErrNotFound
	}
	if err != nil {
		return Article{}, err
	}
	article.PublishedAt = time.Unix(publishedAt, 0).UTC()
	return article, nil
}
