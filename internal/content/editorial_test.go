package content

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestStructuredDraft(t *testing.T) {
	for _, href := range []string{"https://example.org/read?id=1&lang=vi", "http://example.org", "javascript:void(0)", "https://example.org/\nline", "//example.org", "https://guest@example.org/"} {
		d := Draft{Title: "Tin", Body: "Đọc", Blocks: []Block{{Kind: "paragraph", Runs: []Run{{Text: "Đọc", Href: href}}}}}
		valid := href == "https://example.org/read?id=1&lang=vi" || href == "http://example.org"
		if (d.validate() == nil) != valid {
			t.Fatalf("unexpected link validation for %q", href)
		}
	}
	d := Draft{Title: "Tin", Body: "Đọc", Blocks: []Block{{Kind: "heading", Runs: []Run{{Text: "Khác"}}}}}
	if !errors.Is(d.validate(), ErrInvalid) {
		t.Fatal("accepted mismatched body")
	}
}

func TestDraftListPastLastPage(t *testing.T) {
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.CreateDraft(t.Context(), "tin", "Hà Nội", "Bài viết"); err != nil {
		t.Fatal(err)
	}
	page, err := store.ListDrafts(t.Context(), "draft", "Hà Nội", 2)
	if err != nil || len(page.Items) != 0 || page.Total != 1 {
		t.Fatalf("page = %+v, error = %v", page, err)
	}
}
