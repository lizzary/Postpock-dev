package access

import (
	"context"
	"database/sql"
	"strconv"
)

// BindMCP refreshes the status shown to browsers and the terminal when
// primary libraries change. Requests also check the live flag under lease.
// Before the first usable library, setup and recovery use program settings.
func (s *Service) BindMCP(acquire func(context.Context) (*Keys, func(), error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.Background()
	keys, release, err := acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if keys == nil {
		return nil
	}
	s.primary = acquire
	s.mcpEnabled, err = keys.Enabled(ctx)
	return err
}

func (k *Keys) Enabled(ctx context.Context) (enabled bool, err error) {
	err = k.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM settings WHERE key='mcp.enabled' AND value='true')`).Scan(&enabled)
	})
	return
}

// Caller holds the session lock after rechecking authorization.
func (s *Service) setMCP(enabled bool) error {
	ctx := context.Background()
	k, release, err := s.primary(ctx)
	if err != nil {
		return err
	}
	defer release()
	err = k.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES('mcp.enabled',?)
      ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.FormatBool(enabled))
		return err
	})
	if err == nil {
		s.mcpEnabled = enabled
	}
	return err
}
