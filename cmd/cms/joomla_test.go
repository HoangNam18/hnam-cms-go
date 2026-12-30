package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPreviewJoomlaReport(t *testing.T) {
	var out bytes.Buffer
	if err := previewJoomla([]string{"-file", "testdata/joomla-v1.json"}, &out); err != nil {
		t.Fatal(err)
	}
	var report []joomlaCandidate
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	category := "News"
	want := []joomlaCandidate{
		{
			SourceID: 42, ProposedSlug: "launch-notes", Title: "Launch notes",
			SourceCategoryID: 7, SourceCategory: &category,
			UnresolvedAssets: []string{"images/launch.jpg", "images/launch-full.jpg"},
		},
		{
			SourceID: 43, ProposedSlug: "unassigned", Title: "Unassigned",
			SourceCategoryID: 99, UnresolvedAssets: []string{},
		},
	}
	if !reflect.DeepEqual(report, want) {
		t.Fatalf("preview = %s", out.Bytes())
	}
}

func TestPreviewJoomlaDoesNotCreateDatabase(t *testing.T) {
	db := filepath.Join(t.TempDir(), "unused.db")
	if err := run(t.Context(), []string{"-db", db, "preview-joomla", "-file", "testdata/joomla-v1.json"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(db); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database should not be created: stat returned %v", err)
	}
}

func TestReadJoomlaPreviewRejectsInvalidExport(t *testing.T) {
	cases := map[string]string{
		`{"version":2,"articles":[]}`:                "unsupported Joomla export version",
		`{"version":1}`:                              "articles array",
		`{"version":1,"articles":[]} {}`:             "single JSON object",
		`{"version":1,"articles":[{"id":0}]}`:        "articles require positive IDs",
		`{"version":1,"articles":[],"unknown":true}`: "unknown field",
	}
	for raw, want := range cases {
		if _, err := readJoomlaPreview(strings.NewReader(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("readJoomlaPreview(%s) = %v, want %s", raw, err, want)
		}
	}
}
