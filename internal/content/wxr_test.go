package content

import (
	"strings"
	"testing"
)

func TestPreviewWXR(t *testing.T) {
	const fixture = `<rss xmlns:wp="http://wordpress.org/export/1.2/"><channel>
 <wp:wxr_version>1.2</wp:wxr_version>
 <item><wp:post_type>post</wp:post_type><wp:post_name>news</wp:post_name><title>文字 &amp; News</title></item>
 <item><wp:post_type>page</wp:post_type><wp:post_name>info</wp:post_name></item>
 <item><wp:post_type>post</wp:post_type><wp:post_name>news</wp:post_name><wp:post_id>3</wp:post_id></item>
 <item><wp:post_type>post</wp:post_type><wp:post_name>bad slug</wp:post_name></item>
 </channel></rss>`
	report, err := PreviewWXR(strings.NewReader(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Posts) != 1 || report.Posts[0].Title != "文字 & News" || len(report.Unsupported) != 2 || len(report.Conflicts) != 1 || report.Conflicts[0].ID != "3" {
		t.Fatalf("%+v", report)
	}
	for _, bad := range []string{"<rss>", "<rss><channel/></rss>"} {
		if _, err := PreviewWXR(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
