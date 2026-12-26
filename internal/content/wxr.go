package content

import (
	"encoding/xml"
	"fmt"
	"io"
)

type WXRItem struct {
	ID    string `xml:"post_id" json:"id"`
	Title string `xml:"title" json:"title"`
	Slug  string `xml:"post_name" json:"slug"`
	Type  string `xml:"post_type" json:"type"`
}

type WXRReport struct {
	Posts       []WXRItem `json:"posts"`
	Unsupported []WXRItem `json:"unsupported"`
	Conflicts   []WXRItem `json:"slug_conflicts"`
}

// PreviewWXR compares proposed slugs within one export without opening a store.
func PreviewWXR(r io.Reader) (WXRReport, error) {
	var feed struct {
		XMLName xml.Name  `xml:"rss"`
		Version string    `xml:"channel>wxr_version"`
		Items   []WXRItem `xml:"channel>item"`
	}
	if err := xml.NewDecoder(r).Decode(&feed); err != nil {
		return WXRReport{}, err
	}
	if feed.Version == "" {
		return WXRReport{}, fmt.Errorf("missing WXR version")
	}
	report := WXRReport{Posts: []WXRItem{}, Unsupported: []WXRItem{}, Conflicts: []WXRItem{}}
	seen := make(map[string]bool)
	for _, item := range feed.Items {
		switch {
		case item.Type != "post" || len(item.Slug) > 120 || !slugPattern.MatchString(item.Slug):
			report.Unsupported = append(report.Unsupported, item)
		case seen[item.Slug]:
			report.Conflicts = append(report.Conflicts, item)
		default:
			seen[item.Slug] = true
			report.Posts = append(report.Posts, item)
		}
	}
	return report, nil
}
