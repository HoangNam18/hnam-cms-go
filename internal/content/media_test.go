package content_test

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hnamcms/internal/content"
)

func TestMediaMetadataWritesAndLookups(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cms.db")
	store, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	created, err := store.CreateMedia(ctx, content.MediaInput{
		MIMEType:   "Image/PNG",
		StorageKey: "2026/12/ảnh bìa.png",
		AltText:    "  Bến cảng lúc bình minh ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.ID) != 32 || created.MIMEType != "image/png" || created.AltText != "Bến cảng lúc bình minh" || created.CreatedAt <= 0 {
		t.Fatalf("created media = %+v", created)
	}
	other, err := store.CreateMedia(ctx, content.MediaInput{MIMEType: "image/jpeg", StorageKey: "2026/12/khac.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if other.ID == created.ID || other.AltText != "" {
		t.Fatalf("second media = %+v, first ID %s", other, created.ID)
	}
	if err := store.SetMediaAltText(ctx, created.ID, "Cảng Hải Phòng"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() })
	got, err := reopened.GetMedia(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := created
	want.AltText = "Cảng Hải Phòng"
	if got != want {
		t.Fatalf("lookup after reopening = %+v, want %+v", got, want)
	}
	for _, id := range []string{other.ID[:31] + "x", strings.ToUpper(created.ID), "", "../" + created.ID, strings.Repeat("0", 32)} {
		if _, err := reopened.GetMedia(ctx, id); !errors.Is(err, content.ErrMediaNotFound) {
			t.Errorf("GetMedia(%q) error = %v", id, err)
		}
	}
	if err := reopened.SetMediaAltText(ctx, strings.Repeat("0", 32), "Không có"); !errors.Is(err, content.ErrMediaNotFound) {
		t.Fatalf("alt text update for unknown media error = %v", err)
	}
}

func TestMediaMetadataValidation(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	valid := content.MediaInput{MIMEType: "image/webp", StorageKey: "uploads/a.webp", AltText: "Ảnh"}
	if _, err := store.CreateMedia(ctx, valid); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateMedia(ctx, valid); !errors.Is(err, content.ErrDuplicate) {
		t.Fatalf("duplicate storage key error = %v", err)
	}
	invalid := map[string]content.MediaInput{}
	for _, kind := range []string{"", "image", "image/", "/png", "image/png; charset=utf-8", "image/png/extra", "image png"} {
		invalid["MIME "+kind] = content.MediaInput{MIMEType: kind, StorageKey: "ok.png"}
	}
	for _, key := range []string{"", ".", "..", "../outside.png", "/etc/passwd", "a/../b.png", "a//b.png", "a/./b.png", "a/", `a\b.png`, "a\nb.png", "a\x00b.png", strings.Repeat("a", 1025)} {
		invalid["key "+key] = content.MediaInput{MIMEType: "image/png", StorageKey: key}
	}
	invalid["long alt text"] = content.MediaInput{MIMEType: "image/png", StorageKey: "ok.png", AltText: strings.Repeat("ả", 1001)}
	invalid["invalid UTF-8 alt text"] = content.MediaInput{MIMEType: "image/png", StorageKey: "ok.png", AltText: string([]byte{'a', 0xff})}
	for name, input := range invalid {
		if _, err := store.CreateMedia(ctx, input); !errors.Is(err, content.ErrInvalid) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := store.CreateMedia(ctx, content.MediaInput{MIMEType: "image/png", StorageKey: "ok.png", AltText: strings.Repeat("ả", 1000)}); err != nil {
		t.Fatalf("1000-character alt text rejected: %v", err)
	}
}

func TestOpenMediaWhenFileIsMissing(t *testing.T) {
	ctx := t.Context()
	store := newStore(t)
	directory := t.TempDir()
	mediaDir := filepath.Join(directory, "media")
	if err := os.Mkdir(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(mediaDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	media, err := store.CreateMedia(ctx, content.MediaInput{MIMEType: "image/png", StorageKey: "2026/photo.png", AltText: "Chợ nổi"})
	if err != nil {
		t.Fatal(err)
	}
	open := func(id string) (content.Media, error) {
		t.Helper()
		got, file, err := store.OpenMedia(ctx, root, id)
		if (file != nil) == (err != nil) {
			t.Fatalf("OpenMedia returned file %v with error %v", file, err)
		}
		if file != nil {
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || string(data) != "PNG data" {
				t.Fatalf("read media file = %q, %v", data, err)
			}
		}
		return got, err
	}

	got, err := open(media.ID)
	if !errors.Is(err, content.ErrMediaFileMissing) || got != media {
		t.Fatalf("missing parent directory: media = %+v, error = %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(mediaDir, "2026", "photo.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := open(media.ID); !errors.Is(err, content.ErrMediaFileMissing) {
		t.Fatalf("directory in place of the file: error = %v", err)
	}
	if err := os.Remove(filepath.Join(mediaDir, "2026", "photo.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "2026", "photo.png"), []byte("PNG data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := open(media.ID); err != nil || got != media {
		t.Fatalf("present file: media = %+v, error = %v", got, err)
	}
	if err := os.Remove(filepath.Join(mediaDir, "2026", "photo.png")); err != nil {
		t.Fatal(err)
	}
	if got, err := open(media.ID); !errors.Is(err, content.ErrMediaFileMissing) || got.AltText != "Chợ nổi" {
		t.Fatalf("deleted file: media = %+v, error = %v", got, err)
	}
	if again, err := store.GetMedia(ctx, media.ID); err != nil || again != media {
		t.Fatalf("metadata lookup after the file was deleted = %+v, %v", again, err)
	}

	// A symbolic link may not lead the reference outside the media directory.
	if err := os.WriteFile(filepath.Join(directory, "secret.txt"), []byte("PNG data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "secret.txt"), filepath.Join(mediaDir, "2026", "photo.png")); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if _, err := open(media.ID); err == nil || errors.Is(err, content.ErrMediaFileMissing) {
		t.Fatalf("escaping symbolic link: error = %v", err)
	}
	if _, _, err := store.OpenMedia(ctx, root, strings.Repeat("0", 32)); !errors.Is(err, content.ErrMediaNotFound) {
		t.Fatalf("unknown media error = %v", err)
	}
}

func TestMediaTableAddedToExistingDatabase(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "existing.db")
	store, err := content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	// Recreate a database written before media records existed.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "DROP TABLE media"); err != nil {
		t.Fatal(err)
	}
	var before, after int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	store, err = content.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.CreateMedia(ctx, content.MediaInput{MIMEType: "image/png", StorageKey: "a.png"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("media table changed the schema version from %d to %d", before, after)
	}
}
