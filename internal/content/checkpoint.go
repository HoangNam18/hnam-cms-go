package content

import (
	"context"
	"errors"
)

// CheckpointAfterShutdown runs after HTTP handlers have drained. A busy
// database can retain its WAL for recovery by the next SQLite connection.
func (s *Store) CheckpointAfterShutdown(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 0"); err != nil {
		return err
	}
	var busy, logPages, copiedPages int
	if err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &copiedPages); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("database is busy; WAL retained")
	}
	return nil
}
