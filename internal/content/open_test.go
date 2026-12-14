package content

import (
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentFirstOpen(t *testing.T) {
	ctx := t.Context()
	directory := t.TempDir()
	fresh, err := Open(ctx, filepath.Join(directory, "single.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	version := func(store *Store) [2]int {
		t.Helper()
		var user, schema int
		if err := store.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&user); err != nil {
			t.Fatal(err)
		}
		if err := store.db.QueryRowContext(ctx, "PRAGMA schema_version").Scan(&schema); err != nil {
			t.Fatal(err)
		}
		if user < 1 || schema < 1 {
			t.Fatalf("uninitialized database: user_version=%d schema_version=%d", user, schema)
		}
		return [2]int{user, schema}
	}
	// The control tracks the current migrations without freezing this test at v1.
	want := version(fresh)
	t.Logf("single initialization user_version=%d schema_version=%d", want[0], want[1])
	path := filepath.Join(directory, "shared.db")
	var stores [2]*Store
	var errs [2]error
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	for i := range stores {
		ready.Add(1)
		done.Go(func() {
			ready.Done()
			<-start
			stores[i], errs[i] = Open(ctx, path)
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
	for i, store := range stores {
		if errs[i] != nil {
			t.Errorf("Open %d: %v", i, errs[i])
			continue
		}
		defer store.Close()
		if got := version(store); got != want {
			t.Errorf("Open %d got versions %v, want %v", i, got, want)
		}
	}
	if t.Failed() {
		return
	}
	if err := stores[0].CreateDraft(ctx, "hello", "Title", "Body"); err != nil {
		t.Fatal(err)
	}
	if err := stores[1].Publish(ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	if a, err := stores[0].GetPublished(ctx, "hello"); err != nil || a.Title != "Title" {
		t.Fatalf("read after publish: article=%+v err=%v", a, err)
	}
}

func TestOpenConfiguresBusyTimeout(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "timeout.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var timeout int
	if err := store.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if timeout != 5000 {
		t.Fatalf("busy_timeout = %d ms, want 5000", timeout)
	}
}
