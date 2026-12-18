package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hnamcms/internal/content"
)

func TestDatabaseCommandsAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	cms := buildCMS(t, dir)
	run := func(path string, args ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, cms, append([]string{"-db", path, "db"}, args...)...)
		return cmd.CombinedOutput()
	}
	status := func(path string) content.DatabaseStatus {
		t.Helper()
		out, err := run(path, "status", "-json")
		if err != nil {
			t.Fatalf("db status: %v: %s", err, out)
		}
		var result content.DatabaseStatus
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("invalid status JSON: %v: %s", err, out)
		}
		return result
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	t.Run("no implicit creation", func(t *testing.T) {
		path := filepath.Join(dir, "missing.db")
		if out, err := run(path, "status"); err == nil {
			t.Fatalf("unexpected success: %s", out)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("status created a file: %v", err)
		}
	})

	t.Run("old schema stays intact", func(t *testing.T) {
		path := filepath.Join(dir, "version one.db")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		schema := read("../../internal/content/schema.sql")
		if _, err := db.ExecContext(t.Context(), string(schema)); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		before := read(path)
		got := status(path)
		if got.UserVersion != 1 || got.ExpectedVersion <= 1 || !got.PendingMigrations || got.JournalMode == "" || got.Revisions != 0 {
			t.Fatalf("old version: %+v", got)
		}
		out, err := run(path, "status")
		if err != nil || !strings.Contains(string(out), "Pending migrations: true") {
			t.Fatalf("text status: %v: %s", err, out)
		}
		if !bytes.Equal(before, read(path)) {
			t.Fatal("status changed the old database")
		}
	})

	t.Run("existing empty destination", func(t *testing.T) {
		source := filepath.Join(dir, "current.db")
		store, err := content.Open(t.Context(), source)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		out := filepath.Join(dir, "reserved.db")
		if err := os.WriteFile(out, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if result, err := run(source, "backup", "-out", out); err == nil || len(read(out)) != 0 {
			t.Fatalf("expected refusal to overwrite an empty file: %v: %s", err, result)
		}
	})

	t.Run("backup with an active reader", func(t *testing.T) {
		ctx := t.Context()
		path := filepath.Join(dir, "source.db")
		store, err := content.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		if err := store.CreateDraft(ctx, "hello", "Hello", "First revision"); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		reader, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Rollback()
		var count int
		if err := reader.QueryRowContext(ctx, "SELECT count(*) FROM articles").Scan(&count); err != nil {
			t.Fatal(err)
		}
		backup := filepath.Join(dir, "reader's copy.db")
		if out, err := run(path, "backup", "-out", backup); err != nil {
			t.Fatalf("backup: %v: %s", err, out)
		}
		before := read(backup)
		if out, err := run(path, "backup", "-out", backup); err == nil || !bytes.Equal(before, read(backup)) {
			t.Fatalf("did not preserve existing backup: %v: %s", err, out)
		}
		// Read just the copied database in a new directory and process.
		moved := filepath.Join(t.TempDir(), "standalone.db")
		if err := os.WriteFile(moved, before, 0600); err != nil {
			t.Fatal(err)
		}
		got := status(moved)
		if got.UserVersion != got.ExpectedVersion || got.PendingMigrations || got.Articles != 1 || got.Revisions != 1 {
			t.Fatalf("backup status: %+v", got)
		}
	})
}
