package content

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"modernc.org/sqlite"
)

type Schedule struct {
	ID       int64   `json:"id"`
	Revision int64   `json:"revision"`
	DueAt    int64   `json:"due_at"`
	Status   string  `json:"status"`
	Attempts int     `json:"attempts"`
	Error    *string `json:"last_error"`
}

func cancelActive(ctx context.Context, tx *sql.Tx, article int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE publication_jobs SET status='canceled',lease_token=NULL,lease_until=NULL WHERE article_id=? AND status IN ('pending','running')", article)
	return err
}

func (s *Store) Schedule(ctx context.Context, slug, session string, target Publication, due time.Time) (*Schedule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	user, err := userForSession(ctx, tx, session)
	if err != nil {
		return nil, err
	}
	if user.Role != "publisher" && user.Role != "administrator" {
		return nil, ErrForbidden
	}
	if due.Unix() <= time.Now().Unix() {
		return nil, ErrInvalid
	}
	var id, revision, version int64
	var live *int64
	err = tx.QueryRowContext(ctx, "SELECT id,draft_revision_id,lock_version,published_revision_id FROM articles WHERE slug=?", slug).Scan(&id, &revision, &version, &live)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if revision != target.RevisionID || version != target.LockVersion || live != nil && *live == revision {
		return nil, ErrConflict
	}
	if err := cancelActive(ctx, tx, id); err != nil {
		return nil, err
	}
	job := &Schedule{Revision: revision, DueAt: due.Unix(), Status: "pending"}
	err = tx.QueryRowContext(ctx, `INSERT INTO publication_jobs(article_id,revision_id,draft_version,actor_id,due_at,available_at) VALUES(?,?,?,?,?,?) RETURNING id`, id, revision, version, user.ID, job.DueAt, job.DueAt).Scan(&job.ID)
	if err != nil {
		return nil, err
	}
	return job, tx.Commit()
}

func (s *Store) LatestSchedule(ctx context.Context, slug string) (*Schedule, error) {
	var job Schedule
	err := s.db.QueryRowContext(ctx, `SELECT j.id,j.revision_id,j.due_at,j.status,j.attempts,j.last_error FROM publication_jobs j JOIN articles a ON a.id=j.article_id WHERE a.slug=? ORDER BY j.id DESC LIMIT 1`, slug).Scan(&job.ID, &job.Revision, &job.DueAt, &job.Status, &job.Attempts, &job.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &job, err
}

func (s *Store) CancelSchedule(ctx context.Context, slug, session string, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	user, err := userForSession(ctx, tx, session)
	if err != nil {
		return err
	}
	if user.Role != "publisher" && user.Role != "administrator" {
		return ErrForbidden
	}
	result, err := tx.ExecContext(ctx, `UPDATE publication_jobs SET status='canceled',lease_token=NULL,lease_until=NULL WHERE id=? AND article_id=(SELECT id FROM articles WHERE slug=?) AND status IN ('pending','running')`, id, slug)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}

const dueJob = `SELECT id FROM publication_jobs WHERE (status='pending' AND available_at<=?1) OR (status='running' AND lease_until<=?1) ORDER BY available_at,id LIMIT 1`
const maxAttempts = 5

func (s *Store) ClaimDue(ctx context.Context, now int64) (*JobClaim, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, dueJob, now).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var token string
	var attempts int
	err = s.db.QueryRowContext(ctx, `UPDATE publication_jobs SET status='running',attempts=attempts+1,lease_token=lower(hex(randomblob(16))),lease_until=?2+60 WHERE id=?1 AND ((status='pending' AND available_at<=?2) OR (status='running' AND lease_until<=?2)) RETURNING lease_token,attempts`, id, now).Scan(&token, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &JobClaim{ID: id, Token: token, Attempts: attempts}, nil
}

func (s *Store) ProcessClaim(ctx context.Context, claim JobClaim, clock func() time.Time) error {
	id, token, attempts := claim.ID, claim.Token, claim.Attempts
	err := s.executeJob(ctx, id, token, clock)
	if err == nil {
		return nil
	}
	status, reason := "failed", "execution_failed"
	delay := int64(0)
	if storageBusy(err) {
		reason = "storage_busy"
		if attempts < maxAttempts {
			status = "pending"
			delay = 1 << attempts
		}
	}
	_, updateErr := s.db.ExecContext(ctx, `UPDATE publication_jobs SET status=?,last_error=?,available_at=?,lease_token=NULL,lease_until=NULL WHERE id=? AND lease_token=?`, status, reason, clock().Unix()+delay, id, token)
	return errors.Join(fmt.Errorf("publication job %d: %w", id, err), updateErr)
}

func (s *Store) executeJob(ctx context.Context, id int64, token string, clock func() time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := clock().Unix()
	var kind, slug string
	var version, actor int64
	var attempts int
	var allowed bool
	var target Publication
	err = tx.QueryRowContext(ctx, `SELECT j.kind,j.payload_version,a.slug,j.revision_id,j.draft_version,j.actor_id,j.attempts,
 EXISTS(SELECT 1 FROM users u WHERE u.id=j.actor_id AND u.disabled=0 AND u.role IN ('publisher','administrator'))
 FROM publication_jobs j JOIN articles a ON a.id=j.article_id WHERE j.id=? AND j.status='running' AND j.lease_token=? AND j.lease_until>?`, id, token, now).Scan(&kind, &version, &slug, &target.RevisionID, &target.LockVersion, &actor, &attempts, &allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	status := "published"
	var reason *string
	fail := func(state, code string) { status = state; reason = &code }
	switch {
	case attempts > maxAttempts:
		fail("failed", "attempts_exhausted")
	case !allowed:
		fail("forbidden", "permission_revoked")
	case kind == "article.publish" && version == 1:
		_, err := publishInTransaction(ctx, tx, slug, &target, &actor, now)
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
			fail("conflict", "revision_changed")
		} else if err != nil {
			return err
		}
	default:
		fail("failed", "unsupported_job")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE publication_jobs SET status=?,last_error=?,lease_token=NULL,lease_until=NULL WHERE id=? AND lease_token=?`, status, reason, id, token); err != nil {
		return err
	}
	return tx.Commit()
}

// OpenWorker tolerates a concurrent writer during worker startup.
func OpenWorker(ctx context.Context, path string) (*Store, error) {
	for attempt := 0; ; attempt++ {
		store, err := Open(ctx, path)
		if !storageBusy(err) || attempt == 4 {
			return store, err
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 100 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
}

func storageBusy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && (sqliteErr.Code()&255 == 5 || sqliteErr.Code()&255 == 6)
}

func (s *Store) RunWorker(ctx context.Context, once bool) error {
	for retry := 0; ctx.Err() == nil; retry++ {
		worked, err := runJob(ctx, s, time.Now)
		if once {
			if worked || !storageBusy(err) || retry == 4 {
				return err
			}
		}
		if err != nil && ctx.Err() == nil {
			log.Print(err)
		}
		if worked && err == nil {
			continue
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return nil
}

// QueueStatus reports counts and the oldest due job for operators.
type QueueStatus struct {
	Pending   int64  `json:"pending"`
	Running   int64  `json:"running"`
	Failed    int64  `json:"failed"`
	Retries   int64  `json:"retries"`
	OldestDue *int64 `json:"oldest_due_at"`
}

func (s *Store) QueueStatus(ctx context.Context) (QueueStatus, error) {
	var status QueueStatus
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN status='pending' THEN 1 END),
		COUNT(CASE WHEN status='running' THEN 1 END), COUNT(CASE WHEN status='failed' THEN 1 END),
		COUNT(CASE WHEN status='pending' AND attempts>0 THEN 1 END),
		MIN(CASE WHEN status IN ('pending','running') AND due_at<=? THEN due_at END)
		FROM publication_jobs`, time.Now().Unix()).Scan(&status.Pending, &status.Running, &status.Failed, &status.Retries, &status.OldestDue)
	return status, err
}
