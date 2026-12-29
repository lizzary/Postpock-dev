package syncing

import (
	"context"
	"database/sql"
	"time"

	"postpock/internal/connector"
	"postpock/internal/library"
)

type checkRange struct {
	sinceLastSync bool
	days          connector.PostRange
}

func (s Scope) checkRange(zone *time.Location) (checkRange, error) {
	if s.SinceLastSync && (s.From != nil || s.To != nil) {
		return checkRange{}, library.InvalidField("sinceLastSync")
	}
	if s.From == nil && s.To == nil {
		return checkRange{sinceLastSync: s.SinceLastSync}, nil
	}
	if s.From == nil {
		return checkRange{}, library.InvalidField("from")
	}
	from, err := time.Parse(time.DateOnly, *s.From)
	if err != nil || from.Year() < 1 {
		return checkRange{}, library.InvalidField("from")
	}
	days := connector.PostRange{From: dayStart(from, zone)}
	if s.To != nil {
		to, err := time.Parse(time.DateOnly, *s.To)
		if err != nil || to.Before(from) {
			return checkRange{}, library.InvalidField("to")
		}
		days.Until = dayStart(to.AddDate(0, 0, 1), zone)
	}
	return checkRange{days: days}, nil
}

// Resolve each calendar boundary separately. A clock change can skip
// midnight entirely (Santiago) or repeat it (Havana).
func dayStart(day time.Time, zone *time.Location) time.Time {
	y, m, d := day.Date()
	at := time.Date(y, m, d, 0, 0, 0, 0, zone)
	if at.Day() != d || at.Hour() != 0 || at.Minute() != 0 {
		start, end := at.ZoneBounds()
		if at.Format(time.DateOnly) < day.Format(time.DateOnly) {
			return end
		}
		return start
	}
	if prev := at.Add(-time.Nanosecond); prev.Day() == d {
		_, offset := prev.Zone()
		return day.Add(-time.Duration(offset) * time.Second).In(zone)
	}
	return at
}

// Resolve after the platform queue, immediately before reading this author.
// Posts published during pagination must still be eligible on the next check.
func (r checkRange) resolve(previous *int64, started time.Time) (connector.PostRange, time.Time) {
	span := r.days
	if r.sinceLastSync && previous != nil {
		// X reports whole seconds. Reread the boundary second, deduplicating by ID.
		span.From = time.UnixMilli(*previous).Truncate(time.Second)
	}
	if span == (connector.PostRange{}) {
		return span, started
	}
	if span.Until.IsZero() || span.Until.After(started) {
		span.Until = started
	}
	// The first chosen period establishes a baseline. Later checks can extend
	// it only if they cover the gap from the previous baseline.
	if previous != nil {
		last := time.UnixMilli(*previous)
		if last.Before(span.From) || last.After(span.Until) {
			return span, last
		}
	}
	return span, span.Until
}

// checked_at describes the latest successful check for the UI. Only store an
// earlier resume point while the reader has an outstanding gap to catch up on.
func saveCheckpoint(ctx context.Context, tx *sql.Tx, pk int64, started, through time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO checklists(author_id,checked_at) VALUES(?,?)
		ON CONFLICT(author_id) DO UPDATE SET checked_at=excluded.checked_at`, pk, started.UnixMilli()); err != nil {
		return err
	}
	if through.Equal(started) {
		_, err := tx.ExecContext(ctx, `DELETE FROM app_state WHERE key='checkGap:'||?`, pk)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO app_state(key,value) VALUES('checkGap:'||?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, pk, through.UnixMilli())
	return err
}
