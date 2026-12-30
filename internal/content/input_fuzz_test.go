package content

import (
	"encoding/json"
	"strings"
	"testing"
)

func FuzzSlugValidation(f *testing.F) {
	for _, slug := range []string{"cms-24", "", "a--b", "a\n", "Tiếng Việt", "\xff", strings.Repeat("a", 121)} {
		f.Add(slug)
	}
	f.Fuzz(func(t *testing.T, slug string) {
		want := len(slug) > 0 && len(slug) <= 120
		for _, word := range strings.Split(slug, "-") {
			if word == "" || strings.Trim(word, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
				want = false
			}
		}
		if got := validSlug(slug); got != want {
			t.Fatalf("validSlug(%q) = %v, want %v", slug, got, want)
		}
	})
}

func FuzzStructuredBlocks(f *testing.F) {
	f.Add(`[{"kind":"paragraph","runs":[{"text":"Tiếng Việt & English"}]}]`, "Tiếng Việt & English")
	f.Add(`[{"kind":"paragraph","runs":[{"text":"line\u0000"}]}]`, "line\x00")
	f.Add("[\xff]", "text")
	f.Add(`[{"kind":"heading","level":9,"runs":[{"text":"Heading"}]}]`, "Heading")
	f.Fuzz(func(t *testing.T, raw, body string) {
		blocks, err := decodeBlocks(&raw)
		if err != nil || blocks == nil {
			return
		}
		draft := Draft{Title: "Test", Body: body, Blocks: blocks}
		if draft.validate() != nil {
			return
		}
		var lines []string
		for _, block := range blocks {
			var line strings.Builder
			for _, run := range block.Runs {
				if run.Text == "" || strings.ContainsRune(run.Text, 0) {
					t.Fatalf("accepted invalid run text %q", run.Text)
				}
				line.WriteString(run.Text)
			}
			lines = append(lines, line.String())
		}
		if strings.Join(lines, "\n") != body {
			t.Fatal("accepted blocks that differ from the plain text")
		}
		encoded, err := json.Marshal(blocks)
		if err != nil {
			t.Fatal(err)
		}
		raw = string(encoded)
		draft.Blocks, err = decodeBlocks(&raw)
		if err != nil || draft.validate() != nil {
			t.Fatalf("accepted blocks did not round-trip: %v", err)
		}
	})
}
