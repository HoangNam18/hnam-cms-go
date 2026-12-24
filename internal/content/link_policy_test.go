package content

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinkPolicyPreservesRevisionOnRejectedEdits(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const slug = "link-fixture"
	if err := store.CreateDraft(ctx, slug, "Link fixture", "Initial text"); err != nil {
		t.Fatal(err)
	}
	const text = "Read more"
	edit := func(href string, version int64) error {
		return store.Edit(ctx, slug, Draft{Title: "Link fixture", Body: text,
			Blocks: []Block{{Kind: "paragraph", Runs: []Run{{Text: text, Href: href}}}}}, version, nil)
	}
	for _, href := range []string{
		"javascript:", "JaVaScRiPt:", "data:", "vbscript:", "ftp://example.test",
		" https://example.test", "https://example.test/\titem", "https://example.test/\nitem",
		"/news/\u00a0item", "/news/\x00item", "//example.test/path",
		"/\\example.test/path", "https://user@example.test", "/" + strings.Repeat("a", 2048),
	} {
		if err := edit(href, 1); !errors.Is(err, ErrInvalid) {
			t.Fatalf("edit with %q returned %v, want ErrInvalid", href, err)
		}
	}
	history, err := store.GetHistory(ctx, slug)
	if err != nil || history.LockVersion != 1 || len(history.Revisions) != 1 {
		t.Fatalf("rejected edit changed revision history: %+v, %v", history, err)
	}
	for i, href := range []string{"https://example.test/?q=one&lang=vi", "http://example.test", "/articles/site-news?q=1#start", "/"} {
		if err := edit(href, int64(i+1)); err != nil {
			t.Fatalf("valid href %q rejected: %v", href, err)
		}
	}
}
