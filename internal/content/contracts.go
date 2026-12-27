package content

import (
	"context"
	"time"
)

// ArticleReader exposes only the published view of an article.
type ArticleReader interface {
	ListPublishedIndex(context.Context, int, int) ([]ArticleSummary, error)
	ListPublished(context.Context) ([]ArticleSummary, error)
	ListPublishedBetween(context.Context, time.Time, time.Time) ([]ArticleSummary, error)
	GetPublished(context.Context, string) (Article, error)
}

// RevisionWriter is valid only inside the transaction callback.
// AppendDraft must reject stale versions before changing the draft pointer.
type RevisionWriter interface {
	AppendDraft(ctx context.Context, slug string, draft Draft, version int64, author *int64) error
}

type TransactionManager interface {
	WithRevisionTx(context.Context, func(RevisionWriter) error) error
}

func editDraft(ctx context.Context, manager TransactionManager, slug string, draft Draft, version int64, author *int64) error {
	if err := draft.validate(); err != nil {
		return err
	}
	return manager.WithRevisionTx(ctx, func(writer RevisionWriter) error {
		return writer.AppendDraft(ctx, slug, draft, version, author)
	})
}

// A claim belongs to one worker until its lease expires.
type JobClaim struct {
	ID       int64
	Token    string
	Attempts int
}

type JobStore interface {
	ClaimDue(context.Context, int64) (*JobClaim, error)
	ProcessClaim(context.Context, JobClaim, func() time.Time) error
}

func runJob(ctx context.Context, jobs JobStore, clock func() time.Time) (bool, error) {
	claim, err := jobs.ClaimDue(ctx, clock().Unix())
	if err != nil || claim == nil {
		return false, err
	}
	return true, jobs.ProcessClaim(ctx, *claim, clock)
}
