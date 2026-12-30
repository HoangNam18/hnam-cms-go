package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"hnamcms/internal/content"
)

func buildCMS(t *testing.T, dir string) string {
	t.Helper()
	name := "cms"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cms := filepath.Join(dir, name)

	buildCtx, cancelBuild := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancelBuild()
	if out, err := exec.CommandContext(buildCtx, "go", "build", "-mod=readonly", "-o", cms, ".").CombinedOutput(); err != nil {
		t.Fatalf("build cms: %v\n%s", err, out)
	}
	return cms
}

func TestDraftAndPublishAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	cms := buildCMS(t, dir)
	const (
		slug  = "hello"
		title = "Hello"
		body  = "Hello from a separate process.\n"
	)
	db := filepath.Join(dir, "test.db")
	article := filepath.Join(dir, "article.txt")
	if err := os.WriteFile(article, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, cms, append([]string{"-db", db}, args...)...).CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("cms %v: %v\n%s", args, ctx.Err(), out)
		}
		return string(out), err
	}
	out, err := run("draft", "-slug", slug, "-title", title)
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() <= 0 || !strings.Contains(out, "-file is required") {
		t.Fatalf("draft without -file: output=%q, error=%v; want a nonzero exit and the missing-file message", out, err)
	}
	out, err = run("draft", "-slug", slug, "-title", title, "-file", article)
	if err != nil || strings.TrimSpace(out) != "Saved draft "+slug {
		t.Fatalf("draft: output=%q, error=%v", out, err)
	}
	out, err = run("publish", "-slug", slug)
	if err != nil || strings.TrimSpace(out) != "Published article at /articles/"+slug {
		t.Fatalf("publish: output=%q, error=%v", out, err)
	}

	store, err := content.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	published, err := store.GetPublished(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	if published.Title != title || published.Body != body || published.PublishedAt.IsZero() {
		t.Fatalf("published article: %+v", published)
	}
}
