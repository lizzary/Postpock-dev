package library

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func lastPost(ctx context.Context, tx *sql.Tx) (*PostSummary, *time.Time, error) {
	var p PostSummary
	var viewed sql.NullInt64
	row := tx.QueryRowContext(ctx, "SELECT "+summaryColumns+`,coalesce(
		(SELECT CAST(value AS INTEGER) FROM app_state WHERE key='lastPostAt'),p.last_viewed_at)`+postFrom+`
        WHERE p.id=(SELECT value FROM app_state WHERE key='lastPostId')`)
	if err := p.scan(row, &viewed); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if !viewed.Valid {
		return &p, nil, nil
	}
	at := time.UnixMilli(viewed.Int64)
	return &p, &at, nil
}

func (s *Service) RecordView(ctx context.Context, id string) error {
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		now := s.now()
		var last sql.NullInt64
		err := tx.QueryRowContext(ctx, "SELECT last_viewed_at FROM posts WHERE id=?", id).Scan(&last)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// Keep actual visit time separate from the 30-minute statistics window
		// so a quick return to this library wins the combined "last post" slot.
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key,value) VALUES('lastPostId',?),('lastPostAt',?)
            ON CONFLICT(key) DO UPDATE SET value=excluded.value`, id, now.UnixMilli()); err != nil {
			return err
		}
		// 短时间内重开仍需更新首页，只有统计次数需要去重。
		if last.Valid && now.Sub(time.UnixMilli(last.Int64)) < 30*time.Minute {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE posts SET last_viewed_at=? WHERE id=?", now.UnixMilli(), id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO activity_days(day,views) VALUES(local_date(?),1)
            ON CONFLICT(day) DO UPDATE SET views=views+1`, now.UnixMilli())
		return err
	})
	if err == nil {
		s.changed(nil, []string{id})
	}
	return err
}
