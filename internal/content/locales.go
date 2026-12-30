package content

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
)

type SiteLocales struct {
	Default string   `json:"default"`
	Enabled []string `json:"enabled"`
}

var localePattern = regexp.MustCompile(`^([a-zA-Z]{2,8})(-[a-zA-Z]{4})?(-[a-zA-Z]{2}|-[0-9]{3})?((-[a-zA-Z0-9]{5,8}|-[0-9][a-zA-Z0-9]{3})*)$`)

func localeTag(value string) (string, error) {
	parts := localePattern.FindStringSubmatch(value)
	if parts == nil {
		return "", fmt.Errorf("invalid locale tag %q", value)
	}
	var script string
	if parts[2] != "" {
		script = "-" + strings.ToUpper(parts[2][1:2]) + strings.ToLower(parts[2][2:])
	}
	var variants []string
	if parts[4] != "" {
		variants = strings.Split(strings.ToLower(parts[4][1:]), "-")
	}
	seen := make(map[string]bool)
	for _, variant := range variants {
		if seen[variant] {
			return "", fmt.Errorf("duplicate variant in locale tag %q", value)
		}
		seen[variant] = true
	}
	return strings.ToLower(parts[1]) + script + strings.ToUpper(parts[3]) + strings.ToLower(parts[4]), nil
}

func defaultLocales() SiteLocales {
	return SiteLocales{Default: "vi", Enabled: []string{"vi"}}
}

func readLocales(ctx context.Context, tx *sql.Tx) (SiteLocales, error) {
	result := defaultLocales()
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'site_locales')").Scan(&exists); err != nil || !exists {
		return result, err
	}
	var enabled string
	err := tx.QueryRowContext(ctx, "SELECT default_locale, enabled_locales FROM site_locales WHERE id = 1").Scan(&result.Default, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	return result, json.Unmarshal([]byte(enabled), &result.Enabled)
}

func ReadLocales(ctx context.Context, path string) (SiteLocales, error) {
	if path == "" {
		return SiteLocales{}, errors.New("SQLite database path is required")
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return defaultLocales(), nil
	} else if err != nil {
		return SiteLocales{}, err
	}
	db, err := openReadOnly(path)
	if err != nil {
		return SiteLocales{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SiteLocales{}, err
	}
	defer tx.Rollback()
	return readLocales(ctx, tx)
}

func WriteLocales(ctx context.Context, path string, newDefault, enabled *string) (SiteLocales, error) {
	var chosenDefault string
	var chosenEnabled []string
	if newDefault != nil {
		normalized, err := localeTag(*newDefault)
		if err != nil {
			return SiteLocales{}, err
		}
		chosenDefault = normalized
	}
	if enabled != nil {
		for _, tag := range strings.Split(*enabled, ",") {
			normalized, err := localeTag(tag)
			if err != nil {
				return SiteLocales{}, err
			}
			if slices.Contains(chosenEnabled, normalized) {
				return SiteLocales{}, fmt.Errorf("duplicate enabled locale %q", normalized)
			}
			chosenEnabled = append(chosenEnabled, normalized)
		}
	}

	store, err := Open(ctx, path)
	if err != nil {
		return SiteLocales{}, err
	}
	defer store.Close()
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return SiteLocales{}, err
	}
	defer tx.Rollback()
	settings, err := readLocales(ctx, tx)
	if err != nil {
		return settings, err
	}
	if newDefault != nil {
		settings.Default = chosenDefault
	}
	if enabled != nil {
		settings.Enabled = chosenEnabled
	}
	if !slices.Contains(settings.Enabled, settings.Default) {
		return settings, errors.New("default locale must remain enabled")
	}
	encoded, err := json.Marshal(settings.Enabled)
	if err != nil {
		return settings, err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS site_locales (
		id INTEGER PRIMARY KEY CHECK (id = 1), default_locale TEXT NOT NULL, enabled_locales TEXT NOT NULL CHECK (json_valid(enabled_locales))
	)`); err != nil {
		return settings, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO site_locales(id, default_locale, enabled_locales) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET default_locale = excluded.default_locale, enabled_locales = excluded.enabled_locales`,
		settings.Default, string(encoded)); err != nil {
		return settings, err
	}
	return settings, tx.Commit()
}
