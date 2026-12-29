package content

import (
	"path/filepath"
	"testing"
)

func TestFeatureTablesAddedToExistingV6Database(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cms.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	// Remove only the additive tables to simulate a schema-v6 database from main.
	_, dropErr := store.db.ExecContext(ctx, "DROP TABLE article_translations; DROP TABLE translation_groups")
	closeErr := store.Close()
	if dropErr != nil {
		t.Fatal(dropErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var version int
	if err := reopened.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 6 {
		t.Fatalf("user_version = %d, err = %v; want 6", version, err)
	}
	for _, table := range []string{
		"translation_groups",
		"article_translations",
	} {
		var exists bool
		err := reopened.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)", table).Scan(&exists)
		if err != nil || !exists {
			t.Errorf("table %s exists = %t, err = %v; want true", table, exists, err)
		}
	}
}
