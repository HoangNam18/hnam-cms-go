package site

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"hnamcms/internal/content"
)

const exportMarker = ".hnam-static-export"

var exportSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func ExportStatic(ctx context.Context, dbPath, output, origin string) error {
	if output == "" {
		return errors.New("-out is required")
	}
	if origin == "" {
		origin = "http://127.0.0.1:8098"
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || origin != parsed.Scheme+"://"+parsed.Host ||
		(parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "localhost" || net.ParseIP(parsed.Hostname()).IsLoopback()))) {
		return errors.New("origin must be HTTPS or HTTP loopback, with no path")
	}

	absolute, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	if filepath.Dir(absolute) == absolute {
		return errors.New("export output cannot be the filesystem root")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return err
	}
	target := filepath.Join(parent, filepath.Base(absolute))
	existing, err := knownExport(target)
	if err != nil {
		return err
	}

	stage, err := os.MkdirTemp(parent, ".hnam-static-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.Chmod(stage, 0755); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(stage, "articles"), 0755); err != nil {
		return err
	}
	summaries := []content.ArticleSummary{}
	err = content.ReadPublishedSnapshot(ctx, dbPath, func(article content.Article) error {
		if len(article.Slug) > 120 || !exportSlug.MatchString(article.Slug) {
			return errors.New("published article has an invalid slug")
		}
		directory := filepath.Join(stage, "articles", article.Slug)
		if err := os.Mkdir(directory, 0755); err != nil {
			return err
		}
		summaries = append(summaries, article.ArticleSummary)
		return exportPage(filepath.Join(directory, "index.html"), pageData{
			Title: article.Title, Article: &article,
		})
	})
	if err != nil {
		return err
	}
	if err := exportPage(filepath.Join(stage, "index.html"), pageData{Title: "Bài viết", Articles: summaries}); err != nil {
		return err
	}
	if err := exportXML(filepath.Join(stage, "sitemap.xml"), origin, summaries); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, exportMarker), []byte("hnam-cms static export v1\n"), 0644); err != nil {
		return err
	}
	if !existing {
		return os.Rename(stage, target)
	}
	backup, err := os.MkdirTemp(parent, ".hnam-static-old-")
	if err != nil {
		return err
	}
	if err := os.Rename(target, filepath.Join(backup, "export")); err != nil {
		_ = os.Remove(backup)
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		return errors.Join(err, os.Rename(filepath.Join(backup, "export"), target), os.Remove(backup))
	}
	return os.RemoveAll(backup)
}

func knownExport(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("export output must be a real directory")
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) == 0 {
		return true, err
	}
	if err := filepath.WalkDir(path, func(entryPath string, item os.DirEntry, err error) error {
		if err != nil || entryPath == path {
			return err
		}
		relative, err := filepath.Rel(path, entryPath)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		switch {
		case item.IsDir() && relative == "articles":
		case item.IsDir() && len(parts) == 2 && parts[0] == "articles" && exportSlug.MatchString(parts[1]):
		case item.Type().IsRegular() && (relative == exportMarker || relative == "index.html" || relative == "sitemap.xml"):
		case item.Type().IsRegular() && len(parts) == 3 && parts[0] == "articles" && exportSlug.MatchString(parts[1]) && parts[2] == "index.html":
		default:
			return errors.New("export directory contains unexpected or linked files")
		}
		return nil
	}); err != nil {
		return false, err
	}
	marker, err := os.ReadFile(filepath.Join(path, exportMarker))
	if err != nil || string(marker) != "hnam-cms static export v1\n" {
		return false, errors.New("nonempty output directory is not a managed static export")
	}
	return true, nil
}

func exportPage(path string, data pageData) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(page.Execute(file, data), file.Close())
}

func exportXML(path, origin string, summaries []content.ArticleSummary) error {
	type entry struct {
		Location string `xml:"loc"`
	}
	sitemap := struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []entry  `xml:"url"`
	}{URLs: []entry{{origin + "/"}}}
	for _, item := range summaries {
		sitemap.URLs = append(sitemap.URLs, entry{origin + "/articles/" + item.Slug + "/"})
	}
	encoded, err := xml.Marshal(sitemap)
	if err != nil {
		return fmt.Errorf("encode sitemap: %w", err)
	}
	return os.WriteFile(path, append([]byte(xml.Header), encoded...), 0644)
}
