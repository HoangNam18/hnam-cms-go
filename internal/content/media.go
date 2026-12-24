package content

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed media.sql
var mediaSchema string

var (
	ErrMediaNotFound    = errors.New("media record not found")
	ErrMediaFileMissing = errors.New("media file is missing")
)

// Media describes a stored file. The ID never changes, so content can refer
// to it even when the file itself is unavailable.
type Media struct {
	ID         string `json:"id"`
	MIMEType   string `json:"mime_type"`
	StorageKey string `json:"storage_key"`
	AltText    string `json:"alt_text"`
	CreatedAt  int64  `json:"created_at"`
}

// MediaInput is the metadata for a new record. StorageKey is a
// slash-separated path relative to the media directory.
type MediaInput struct {
	MIMEType   string
	StorageKey string
	AltText    string
}

func normalizeMIMEType(value string) (string, error) {
	kind, params, err := mime.ParseMediaType(value)
	main, sub, ok := strings.Cut(kind, "/")
	if err != nil || len(params) > 0 || !ok || main == "" || sub == "" || strings.Contains(sub, "/") || len(kind) > 127 {
		return "", fmt.Errorf("%w: MIME type must be a type/subtype without parameters", ErrInvalid)
	}
	return kind, nil
}

func validStorageKey(key string) bool {
	if len(key) > 1024 || key == "." || !fs.ValidPath(key) || strings.Contains(key, `\`) {
		return false
	}
	return !strings.ContainsFunc(key, unicode.IsControl)
}

func normalizeAltText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 1000 || strings.ContainsRune(text, 0) {
		return "", fmt.Errorf("%w: alt text must be UTF-8 with at most 1000 characters", ErrInvalid)
	}
	return text, nil
}

func validMediaID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}

// CreateMedia records metadata for a file that already exists in storage.
// An empty alt text marks a decorative image.
func (s *Store) CreateMedia(ctx context.Context, input MediaInput) (Media, error) {
	kind, err := normalizeMIMEType(input.MIMEType)
	if err != nil {
		return Media{}, err
	}
	if !validStorageKey(input.StorageKey) {
		return Media{}, fmt.Errorf("%w: storage key must be a relative slash-separated path without dot segments", ErrInvalid)
	}
	alt, err := normalizeAltText(input.AltText)
	if err != nil {
		return Media{}, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return Media{}, err
	}
	media := Media{ID: hex.EncodeToString(raw), MIMEType: kind, StorageKey: input.StorageKey, AltText: alt, CreatedAt: time.Now().Unix()}
	result, err := s.db.ExecContext(ctx, `INSERT INTO media (id, mime_type, storage_key, alt_text, created_at)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT (storage_key) DO NOTHING`,
		media.ID, media.MIMEType, media.StorageKey, media.AltText, media.CreatedAt)
	if err != nil {
		return Media{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return Media{}, err
	}
	if count == 0 {
		return Media{}, fmt.Errorf("%w: storage key already has a media record", ErrDuplicate)
	}
	return media, nil
}

func (s *Store) GetMedia(ctx context.Context, id string) (Media, error) {
	media := Media{ID: id}
	if !validMediaID(id) {
		return Media{}, ErrMediaNotFound
	}
	err := s.db.QueryRowContext(ctx, `SELECT mime_type, storage_key, alt_text, created_at FROM media WHERE id = ?`, id).
		Scan(&media.MIMEType, &media.StorageKey, &media.AltText, &media.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrMediaNotFound
	}
	if err != nil {
		return Media{}, err
	}
	return media, nil
}

// SetMediaAltText replaces the alt text and keeps the ID and file reference.
func (s *Store) SetMediaAltText(ctx context.Context, id, text string) error {
	alt, err := normalizeAltText(text)
	if err != nil {
		return err
	}
	if !validMediaID(id) {
		return ErrMediaNotFound
	}
	result, err := s.db.ExecContext(ctx, `UPDATE media SET alt_text = ? WHERE id = ?`, alt, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrMediaNotFound
	}
	return nil
}

// OpenMedia returns the record and its file opened inside root. A record whose
// file is absent or is not a regular file returns the metadata with
// ErrMediaFileMissing, so a page can still show the alt text. The root keeps
// stored references from reaching files outside the media directory.
func (s *Store) OpenMedia(ctx context.Context, root *os.Root, id string) (Media, *os.File, error) {
	media, err := s.GetMedia(ctx, id)
	if err != nil {
		return Media{}, nil, err
	}
	if !validStorageKey(media.StorageKey) {
		return media, nil, fmt.Errorf("%w: stored media reference is not a relative path", ErrInvalid)
	}
	file, err := root.Open(filepath.FromSlash(media.StorageKey))
	if errors.Is(err, fs.ErrNotExist) {
		return media, nil, ErrMediaFileMissing
	}
	if err != nil {
		return media, nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = ErrMediaFileMissing
	}
	if err != nil {
		file.Close()
		return media, nil, err
	}
	return media, file, nil
}
