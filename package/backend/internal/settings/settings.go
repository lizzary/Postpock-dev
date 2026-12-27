// Package settings persists the user preferences of a single library.
package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"postpock/internal/events"
	"postpock/internal/store"
)

type Values struct {
	Language    string `json:"language"`
	Theme       string `json:"theme"`
	SyncThreads int    `json:"syncThreads"`
}

type Patch struct {
	Language    *string `json:"language"`
	Theme       *string `json:"theme"`
	SyncThreads *int    `json:"syncThreads"`
}

type InvalidField string

func (f InvalidField) Error() string { return "invalid setting: " + string(f) }

func (v Values) validate() error {
	if v.Language != "zh-CN" && v.Language != "en" {
		return InvalidField("language")
	}
	if v.Theme != "light" && v.Theme != "dark" {
		return InvalidField("theme")
	}
	if v.SyncThreads < 1 || v.SyncThreads > 8 {
		return InvalidField("syncThreads")
	}
	return nil
}

type Service struct {
	db    *store.DB
	bus   *events.Bus
	mu    sync.RWMutex
	value Values
}

// inherit applies only on creation. An existing library always owns its settings.
func Open(ctx context.Context, db *store.DB, bus *events.Bus, inherit *Values) (*Service, error) {
	s := &Service{db: db, bus: bus}
	err := db.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT
			(SELECT value FROM settings WHERE key='language'),
			(SELECT value FROM settings WHERE key='theme'),
			(SELECT value FROM settings WHERE key='syncThreads')
			WHERE EXISTS (SELECT 1 FROM settings WHERE key='language')`).Scan(&s.value.Language, &s.value.Theme, &s.value.SyncThreads)
	})
	if errors.Is(err, sql.ErrNoRows) {
		s.value = Values{Language: "zh-CN", Theme: "light", SyncThreads: 4}
		if inherit != nil {
			s.value = *inherit
		}
		err = s.save(ctx, s.value)
	}
	if err != nil {
		return nil, fmt.Errorf("open library settings: %w", err)
	}
	if err = s.value.validate(); err != nil {
		return nil, fmt.Errorf("stored settings: %w", err)
	}
	return s, nil
}

func (s *Service) Snapshot() Values {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.value
}

func (s *Service) save(ctx context.Context, v Values) error {
	if err := v.validate(); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value)
			VALUES ('language',?),('theme',?),('syncThreads',?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, v.Language, v.Theme, v.SyncThreads)
		return err
	})
}

func (s *Service) Update(ctx context.Context, p Patch) (Values, error) {
	if p == (Patch{}) {
		return Values{}, InvalidField("body")
	}
	s.mu.Lock()
	next := s.value
	if p.Language != nil {
		next.Language = *p.Language
	}
	if p.Theme != nil {
		next.Theme = *p.Theme
	}
	if p.SyncThreads != nil {
		next.SyncThreads = *p.SyncThreads
	}
	changed := s.value != next
	if changed {
		if err := s.save(ctx, next); err != nil {
			s.mu.Unlock()
			return Values{}, fmt.Errorf("save library settings: %w", err)
		}
		s.value = next
	}
	s.mu.Unlock()
	if changed {
		s.bus.Publish(events.Change{Topic: events.Settings})
	}
	return next, nil
}
