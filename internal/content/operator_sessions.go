package content

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SessionExpiries lists only active expiries for an existing account.
func (s *Store) SessionExpiries(ctx context.Context, username string) ([]int64, error) {
	var userID int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM users WHERE username = ?", username).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT expires_at FROM sessions
		WHERE user_id = ? AND expires_at > ? ORDER BY expires_at`, userID, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	expiries := []int64{}
	for rows.Next() {
		var expiry int64
		if err := rows.Scan(&expiry); err != nil {
			return nil, err
		}
		expiries = append(expiries, expiry)
	}
	return expiries, rows.Err()
}

func (s *Store) RevokeSessions(ctx context.Context, username string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE username = ?", username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", id)
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return count, tx.Commit()
}
