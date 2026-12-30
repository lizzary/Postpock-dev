package connect

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector"
	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/store"
)

type storage struct {
	db  *store.DB
	bus *events.Bus
}

func newStorage(db *store.DB, bus *events.Bus) *storage {
	return &storage{db: db, bus: bus}
}

// The session stays internal. Neither the encrypted blob nor decrypted storage
// belongs in the connection status, events, or error messages.
type record struct {
	account  connector.Account
	browser  string
	revision int64
	invalid  bool
	count    int
	state    []byte
}

// Explicitly keep only cookies and local storage. Playwright can also export
// credentials and an origin's private file system.
func scopedState(info connector.Info, raw []byte) ([]byte, error) {
	type origin struct {
		URL   string         `json:"origin"`
		Items []pw.NameValue `json:"localStorage"`
	}
	var state struct {
		Cookies []pw.Cookie `json:"cookies"`
		Origins []origin    `json:"origins"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return nil, connector.ErrIncomplete
	}
	allowed := func(url string) bool {
		for _, domain := range info.Domains {
			if strings.EqualFold(url, "https://"+domain) || strings.EqualFold(url, "https://"+domain+":443") {
				return true
			}
		}
		return false
	}
	state.Cookies = slices.DeleteFunc(state.Cookies, func(c pw.Cookie) bool {
		domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
		return !slices.Contains(info.Domains, domain) || (c.PartitionKey != nil && !allowed(*c.PartitionKey))
	})
	if len(state.Cookies) == 0 {
		return nil, connector.ErrIncomplete
	}
	state.Origins = slices.DeleteFunc(state.Origins, func(o origin) bool { return !allowed(o.URL) })
	if state.Origins == nil {
		state.Origins = []origin{}
	}
	return json.Marshal(state)
}

func (s *storage) load(ctx context.Context, platform string) (record, error) {
	var r record
	var account, sealed []byte
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT c.account,coalesce(c.browser,''),c.revision,c.invalid,c.session,
            (SELECT count(*) FROM account_authors WHERE platform_id=c.platform_id)
            FROM connections c JOIN platforms p ON p.pk=c.platform_id WHERE p.id=?`, platform).
			Scan(&account, &r.browser, &r.revision, &r.invalid, &sealed, &r.count)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return record{}, ErrNotConnected
	}
	if err != nil {
		return record{}, fmt.Errorf("read connection: %w", err)
	}
	if err := json.Unmarshal(account, &r.account); err != nil {
		return record{}, errors.New("invalid saved account")
	}
	if r.invalid {
		return r, nil
	}
	raw, err := host.Unprotect(sealed)
	if err == nil {
		site, ok := connector.Lookup(platform)
		if !ok {
			return record{}, ErrNotConnected
		}
		r.state, err = scopedState(site.Info(), raw)
	}
	if err != nil {
		// Another Windows user cannot decrypt this session. Preserve the
		// account and list and let the user explicitly reconnect.
		r.invalid = true
		// A promotion is validated before the primary switch commits. Never
		// erase a dormant session if the user cannot complete the switch.
		if s.db.Primary.Load() != nil {
			return r, nil
		}
		return r, s.expire(ctx, platform, r.revision)
	}
	return r, nil
}

func (s *storage) save(ctx context.Context, info connector.Info, expected int64, choice string,
	account connector.Account, authors []connector.Author, state []byte) (record, error) {
	if account.ID == "" {
		return record{}, connector.ErrIncomplete
	}
	for _, a := range authors {
		if a.ID == "" || a.Handle == "" || strings.TrimSpace(a.Name) == "" {
			return record{}, connector.ErrIncomplete
		}
	}
	raw, err := scopedState(info, state)
	if err != nil {
		return record{}, err
	}
	sealed, err := host.Protect(raw)
	if err != nil {
		return record{}, fmt.Errorf("protect platform session: %w", err)
	}
	me, err := json.Marshal(account)
	if err != nil {
		return record{}, err
	}
	if authors == nil {
		authors = []connector.Author{}
	}
	list, err := json.Marshal(authors)
	if err != nil {
		return record{}, err
	}
	r := record{account: account, browser: choice, revision: expected, count: len(authors), state: raw}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		var pk int64
		if expected == 0 {
			// Never reuse a revision after disconnecting and reconnecting,
			// even if both operations involve the same account.
			if err := tx.QueryRowContext(ctx, `INSERT INTO app_state(key,value) VALUES('connectionRevision',1)
                ON CONFLICT(key) DO UPDATE SET value=value+1 RETURNING value`).Scan(&r.revision); err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, `INSERT INTO connections(platform_id,account,browser,session,revision)
                VALUES((SELECT pk FROM platforms WHERE id=?),?,?,?,?)
                ON CONFLICT(platform_id) DO UPDATE SET account=excluded.account,browser=excluded.browser,
                    session=excluded.session,revision=excluded.revision,invalid=0
                RETURNING platform_id`, info.ID, string(me), choice, sealed, r.revision).Scan(&pk); err != nil {
				return err
			}
		} else {
			err := tx.QueryRowContext(ctx, `UPDATE connections SET account=?,browser=?,session=?
                WHERE platform_id=(SELECT pk FROM platforms WHERE id=?) AND revision=? AND invalid=0
                AND account->>'id'=? RETURNING platform_id`, string(me), choice, sealed, info.ID, expected, account.ID).Scan(&pk)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrConflict
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM account_authors WHERE platform_id=?", pk); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO account_authors(platform_id,remote_id,handle,name,profile)
            SELECT ?, value->>'id',value->>'handle',value->>'name',json_remove(value,'$.id','$.handle','$.name')
            FROM json_each(?)`, pk, string(list))
		return err
	})
	if err != nil {
		return record{}, fmt.Errorf("save platform connection: %w", err)
	}
	return r, nil
}

func (s *storage) writeState(ctx context.Context, info connector.Info, rev int64, state []byte) error {
	raw, err := scopedState(info, state)
	if err != nil {
		return err
	}
	sealed, err := host.Protect(raw)
	if err != nil {
		return fmt.Errorf("protect platform session: %w", err)
	}
	return s.updateSession(ctx, info.ID, rev, sealed)
}

func (s *storage) expire(ctx context.Context, platform string, rev int64) error {
	return s.updateSession(ctx, platform, rev, nil)
}

func (s *storage) updateSession(ctx context.Context, platform string, rev int64, sealed []byte) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE connections SET session=?,invalid=?
            WHERE platform_id=(SELECT pk FROM platforms WHERE id=?) AND revision=? AND invalid=0`,
			sealed, sealed == nil, platform, rev)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err == nil && n == 0 {
			return ErrConflict
		}
		return err
	})
}

func (s *storage) disconnect(ctx context.Context, platform string) error {
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM connections WHERE platform_id=(SELECT pk FROM platforms WHERE id=?)", platform)
		return err
	})
}
