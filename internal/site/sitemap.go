package site

import (
	"bytes"
	"encoding/xml"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hnamcms/internal/content"
)

const SitemapNamespace = "http://www.sitemaps.org/schemas/sitemap/0.9"

type SitemapURLSet struct {
	XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
	URLs    []SitemapURL `xml:"url"`
}

type SitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func ValidateOrigin(origin string) error {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Hostname() == "" ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Scheme != "https" && (parsed.Scheme != "http" || !isLoopbackHost(parsed.Hostname()))) ||
		origin != parsed.Scheme+"://"+parsed.Host {
		return errors.New("origin must be an HTTPS origin or an HTTP loopback origin with no trailing slash")
	}
	return nil
}

func CanonicalOrigin(origin string, listener net.Addr) (string, error) {
	if origin != "" {
		if err := ValidateOrigin(origin); err != nil {
			return "", err
		}
		return origin, nil
	}
	if listener != nil {
		if host, _, err := net.SplitHostPort(listener.String()); err == nil && isLoopbackHost(host) {
			return "http://" + listener.String(), nil
		}
	}
	return "", nil
}

func CanonicalArticleURL(origin, slug string) string {
	return origin + "/articles/" + url.PathEscape(slug)
}

func RenderSitemap(origin string, articles []content.ArticleSummary) ([]byte, error) {
	entries := make([]SitemapURL, 0, len(articles))
	for _, article := range articles {
		entry := SitemapURL{
			Loc: CanonicalArticleURL(origin, article.Slug),
		}
		if !article.PublishedAt.IsZero() {
			entry.LastMod = article.PublishedAt.UTC().Format(time.RFC3339)
		}
		entries = append(entries, entry)
	}
	return RenderSitemapEntries(entries)
}

func RenderSitemapEntries(entries []SitemapURL) ([]byte, error) {
	body, err := xml.MarshalIndent(SitemapURLSet{URLs: entries}, "", "  ")
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString(xml.Header)
	out.Write(body)
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func resolveSitemapOrigin(configured string, allowRequestHost bool, r *http.Request) (string, bool) {
	if configured != "" {
		return configured, true
	}
	if !allowRequestHost || r.Host == "" || strings.ContainsAny(r.Host, "/?#@ \t\r\n") {
		return "", false
	}
	candidate := "http://" + r.Host
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" ||
		candidate != parsed.Scheme+"://"+parsed.Host {
		return "", false
	}
	return candidate, true
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}
