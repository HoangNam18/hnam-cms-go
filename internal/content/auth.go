package content

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const SessionSeconds = 12 * 60 * 60

var (
	ErrUnauthorized = errors.New("authentication required")
	ErrForbidden    = errors.New("permission denied")
	usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func passwordHash(password, salt []byte) []byte {
	return argon2.IDKey(password, salt, 2, 19*1024, 1, 32)
}

func validateProvisionedPassword(password []byte) error {
	if len(password) > 1024 || !utf8.Valid(password) || utf8.RuneCount(password) < 12 || len(bytes.TrimSpace(password)) == 0 {
		return errors.New("password must contain at least 12 Unicode characters, include a non-whitespace character, and use at most 1024 UTF-8 bytes")
	}
	return nil
}

func (s *Store) CreateUser(ctx context.Context, username, role string, password []byte) error {
	if !usernamePattern.MatchString(username) {
		return errors.New("username must have 1–64 lowercase ASCII letters, digits, hyphens or underscores and start with a letter or digit")
	}
	if role != "editor" && role != "publisher" && role != "administrator" {
		return errors.New("role must be editor, publisher, or administrator")
	}
	if err := validateProvisionedPassword(password); err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (username, role, salt, password_hash) VALUES (?, ?, ?, ?)`,
		username, role, salt, passwordHash(password, salt))
	return err
}

func (s *Store) DisableUser(ctx context.Context, username string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET disabled = 1 WHERE username = ?`, username)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = (SELECT id FROM users WHERE username = ?)`, username); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Login(ctx context.Context, username, password, oldSession string) (User, string, error) {
	var user User
	if !usernamePattern.MatchString(username) || len(password) > 1024 {
		return user, "", ErrUnauthorized
	}
	salt, expected := make([]byte, 16), make([]byte, 32)
	err := s.db.QueryRowContext(ctx, `SELECT id, username, role, salt, password_hash
		FROM users WHERE username = ? AND disabled = 0`, username).
		Scan(&user.ID, &user.Username, &user.Role, &salt, &expected)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return user, "", err
	}
	if subtle.ConstantTimeCompare(passwordHash([]byte(password), salt), expected) != 1 || err != nil {
		return user, "", ErrUnauthorized
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return user, "", err
	}
	token := hex.EncodeToString(raw)
	hash, _ := tokenDigest(token)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return user, "", err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now); err != nil {
		return user, "", err
	}
	if previous, valid := tokenDigest(oldSession); valid {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, previous[:]); err != nil {
			return user, "", err
		}
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at)
		SELECT ?, id, ? FROM users WHERE id = ? AND disabled = 0`, hash[:], now+SessionSeconds, user.ID)
	if err != nil {
		return user, "", err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return user, "", err
	}
	if count != 1 {
		return user, "", ErrUnauthorized
	}
	return user, token, tx.Commit()
}

func tokenDigest(token string) ([32]byte, bool) {
	if len(token) != 64 {
		return [32]byte{}, false
	}
	raw, err := hex.DecodeString(token)
	return sha256.Sum256(raw), err == nil
}

type sessionQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func userForSession(ctx context.Context, query sessionQuery, token string) (User, error) {
	var user User
	hash, valid := tokenDigest(token)
	if !valid {
		return user, ErrUnauthorized
	}
	err := query.QueryRowContext(ctx, `SELECT u.id, u.username, u.role FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ? AND u.disabled = 0`, hash[:], time.Now().Unix()).
		Scan(&user.ID, &user.Username, &user.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return user, ErrUnauthorized
	}
	return user, err
}

func (s *Store) SessionUser(ctx context.Context, token string) (User, error) {
	return userForSession(ctx, s.db, token)
}

func (s *Store) Logout(ctx context.Context, token string) error {
	hash, valid := tokenDigest(token)
	if !valid {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hash[:])
	return err
}
