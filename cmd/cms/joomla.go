package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const maxJoomlaExportBytes = 16 << 20

type joomlaExport struct {
	Version    int              `json:"version"`
	Categories []joomlaCategory `json:"categories"`
	Articles   []joomlaArticle  `json:"articles"`
}

type joomlaCategory struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type joomlaArticle struct {
	ID         int64  `json:"id"`
	Alias      string `json:"alias"`
	Title      string `json:"title"`
	CategoryID int64  `json:"catid"`
	Images     struct {
		Intro string `json:"image_intro"`
		Full  string `json:"image_fulltext"`
	} `json:"images"`
}

type joomlaCandidate struct {
	SourceID         int64    `json:"source_id"`
	ProposedSlug     string   `json:"proposed_slug"`
	Title            string   `json:"title"`
	SourceCategoryID int64    `json:"source_category_id"`
	SourceCategory   *string  `json:"source_category"`
	UnresolvedAssets []string `json:"unresolved_assets"`
}

func previewJoomla(args []string, output io.Writer) error {
	options := flag.NewFlagSet("preview-joomla", flag.ContinueOnError)
	path := options.String("file", "", "normalized Joomla version 1 JSON export")
	if err := options.Parse(args); err != nil {
		return err
	}
	if options.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument %q", options.Arg(0))
	}
	if *path == "" {
		return errors.New("-file is required")
	}
	file, err := os.Open(*path)
	if err != nil {
		return fmt.Errorf("open Joomla export: %w", err)
	}
	defer file.Close()

	candidates, err := readJoomlaPreview(file)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(candidates)
}

func readJoomlaPreview(source io.Reader) ([]joomlaCandidate, error) {
	raw, err := io.ReadAll(io.LimitReader(source, maxJoomlaExportBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Joomla export: %w", err)
	}
	if len(raw) > maxJoomlaExportBytes {
		return nil, errors.New("Joomla export exceeds 16 MiB")
	}
	var export joomlaExport
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&export); err != nil {
		return nil, fmt.Errorf("decode Joomla export: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return nil, errors.New("Joomla export must contain a single JSON object")
	}
	if export.Version != 1 {
		return nil, fmt.Errorf("unsupported Joomla export version %d; expected 1", export.Version)
	}
	if export.Articles == nil {
		return nil, errors.New("Joomla export must contain an articles array")
	}
	categories := make(map[int64]string, len(export.Categories))
	for _, category := range export.Categories {
		if category.ID <= 0 || strings.TrimSpace(category.Title) == "" {
			return nil, errors.New("Joomla categories require positive IDs and nonblank titles")
		}
		if _, exists := categories[category.ID]; exists {
			return nil, fmt.Errorf("duplicate Joomla category ID %d", category.ID)
		}
		categories[category.ID] = category.Title
	}

	candidates := make([]joomlaCandidate, 0, len(export.Articles))
	seen := make(map[int64]bool, len(export.Articles))
	for _, article := range export.Articles {
		if article.ID <= 0 || strings.TrimSpace(article.Alias) == "" || strings.TrimSpace(article.Title) == "" {
			return nil, errors.New("Joomla articles require positive IDs, nonblank aliases and nonblank titles")
		}
		if seen[article.ID] {
			return nil, fmt.Errorf("duplicate Joomla article ID %d", article.ID)
		}
		seen[article.ID] = true
		candidate := joomlaCandidate{
			SourceID:         article.ID,
			ProposedSlug:     article.Alias,
			Title:            article.Title,
			SourceCategoryID: article.CategoryID,
			UnresolvedAssets: make([]string, 0, 2),
		}
		if category, found := categories[article.CategoryID]; found {
			candidate.SourceCategory = &category
		}
		for _, asset := range []string{article.Images.Intro, article.Images.Full} {
			asset = strings.TrimSpace(asset)
			if asset != "" && (len(candidate.UnresolvedAssets) == 0 || candidate.UnresolvedAssets[0] != asset) {
				candidate.UnresolvedAssets = append(candidate.UnresolvedAssets, asset)
			}
		}
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}
