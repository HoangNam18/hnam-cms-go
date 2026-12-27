package content

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestRevisionTransactionRollsBackAfterAppend(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "cms.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.CreateDraft(ctx, "sample", "Initial", "Body"); err != nil {
		t.Fatal(err)
	}
	before, err := store.GetHistory(ctx, "sample")
	if err != nil {
		t.Fatal(err)
	}
	abort := errors.New("abort after append")
	err = store.WithRevisionTx(ctx, func(writer RevisionWriter) error {
		draft := Draft{Title: "Changed", Body: "Updated"}
		if err := writer.AppendDraft(ctx, "sample", draft, before.LockVersion, nil); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("unexpected transaction result: %v", err)
	}
	after, err := store.GetHistory(ctx, "sample")
	if err != nil {
		t.Fatal(err)
	}
	if after.LockVersion != before.LockVersion || after.DraftRevisionID != before.DraftRevisionID || len(after.Revisions) != 1 {
		t.Fatalf("aborted revision persisted: %+v", after)
	}
}
