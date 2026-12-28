package indexing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"postpock/internal/events"
	"postpock/internal/settings"
)

type Rule struct {
	Enabled    bool `json:"enabled"`
	Every      int  `json:"every"`
	Remind     bool `json:"remind"`
	Background bool `json:"background"`
}

type Settings struct {
	OnCreate  Options `json:"onCreate"`
	OnSync    Options `json:"onSync"`
	Automatic bool    `json:"automatic"`
	Reminders bool    `json:"reminders"`
	Count     Rule    `json:"count"`
	Time      Rule    `json:"time"`
}

type RulePatch struct {
	Enabled    *bool `json:"enabled"`
	Every      *int  `json:"every"`
	Remind     *bool `json:"remind"`
	Background *bool `json:"background"`
}

type Patch struct {
	OnCreate  *Options   `json:"onCreate"`
	OnSync    *Options   `json:"onSync"`
	Automatic *bool      `json:"automatic"`
	Reminders *bool      `json:"reminders"`
	Count     *RulePatch `json:"count"`
	Time      *RulePatch `json:"time"`
}

type Reminder struct {
	At    time.Time `json:"at"`
	Count bool      `json:"count"`
	Time  bool      `json:"time"`
}

type Overview struct {
	Stats
	Settings Settings  `json:"settings"`
	Reminder *Reminder `json:"reminder"`
	Schedule Schedule  `json:"schedule"`
}

// Schedule describes the thresholds shown beside the two rule editors.
// A library with no previous index uses the time the rule started tracking.
type Schedule struct {
	CountStep int        `json:"countStep"`
	NextCount int        `json:"nextCount"`
	TimeDueAt *time.Time `json:"timeDueAt"`
}

func (c Settings) countStep() int { return max(5, c.Count.Every) }

func (p progress) timeDue(c Settings, stats Stats) *time.Time {
	since := p.Since
	if stats.LastIndexedAt != nil {
		since = *stats.LastIndexedAt
	}
	if since.IsZero() || stats.Pending == 0 {
		return nil
	}
	due := since.Add(time.Duration(c.Time.Every) * time.Hour)
	if repeat := p.Fired.Add(24 * time.Hour); repeat.After(due) {
		due = repeat
	}
	return &due
}

// Bucket follows the count down as well as up. A bulk change crossing several
// thresholds records only its final bucket. The time rule uses wall-clock UTC
// so a restart or local daylight saving change cannot shorten the interval.
type progress struct {
	Bucket       int
	Since, Fired time.Time
	Reminder     *Reminder
}

func loadRules(ctx context.Context, tx *sql.Tx) (Settings, progress, error) {
	cfg := Settings{Automatic: true, Reminders: true, Count: Rule{Every: 10, Remind: true}, Time: Rule{Every: 168, Remind: true}}
	var state progress
	var settingsJSON, stateJSON string
	err := tx.QueryRowContext(ctx, `SELECT
  COALESCE((SELECT value FROM settings WHERE key='index'), '{}'),
  COALESCE((SELECT value FROM app_state WHERE key='indexRules'), '{}')`).Scan(&settingsJSON, &stateJSON)
	if err == nil {
		err = json.Unmarshal([]byte(settingsJSON), &cfg)
	}
	if err == nil {
		err = json.Unmarshal([]byte(stateJSON), &state)
	}
	return cfg, state, err
}

func saveRules(ctx context.Context, tx *sql.Tx, cfg Settings, state progress) error {
	config, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings(key,value) VALUES('index',?)", string(config)); err != nil {
		return err
	}
	return saveProgress(ctx, tx, state)
}

func saveProgress(ctx context.Context, tx *sql.Tx, state progress) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO app_state(key,value) VALUES('indexRules',?)", string(data))
	return err
}

func (s *Service) rulesSnapshot(ctx context.Context) (cfg Settings, p progress, err error) {
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		cfg, p, err = loadRules(ctx, tx)
		return err
	})
	return
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	cfg, _, err := s.rulesSnapshot(ctx)
	return cfg, err
}

func (s *Service) Overview(ctx context.Context) (Overview, error) {
	cfg, p, err := s.rulesSnapshot(ctx)
	if err != nil {
		return Overview{}, err
	}
	stats, err := s.Stats(ctx)
	if s.models.Current("text").ID == "" || stats.Pending == 0 {
		p.Reminder = nil
	}
	step := cfg.countStep()
	return Overview{stats, cfg, p.Reminder, Schedule{
		CountStep: step, NextCount: (stats.Unindexed/step + 1) * step, TimeDueAt: p.timeDue(cfg, stats),
	}}, err
}

func (r *Rule) apply(in *RulePatch, field string) error {
	if in == nil {
		return nil
	}
	if *in == (RulePatch{}) {
		return settings.InvalidField(field)
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if in.Remind != nil {
		r.Remind = *in.Remind
	}
	if in.Background != nil {
		r.Background = *in.Background
	}
	if in.Every != nil {
		r.Every = *in.Every
	}
	if r.Every < 1 || field == "time" && r.Every > int((1<<63-1)/time.Hour) {
		return settings.InvalidField(field + ".every")
	}
	return nil
}

func (s *Service) Update(ctx context.Context, in Patch) (Settings, error) {
	if in == (Patch{}) {
		return Settings{}, settings.InvalidField("body")
	}
	return s.editRules(ctx, func(c *Settings, p *progress) error {
		old := *c
		if in.OnCreate != nil {
			c.OnCreate = *in.OnCreate
		}
		if in.OnSync != nil {
			c.OnSync = *in.OnSync
		}
		if in.Automatic != nil {
			c.Automatic = *in.Automatic
		}
		if in.Reminders != nil {
			c.Reminders = *in.Reminders
		}
		if err := c.Count.apply(in.Count, "count"); err != nil {
			return err
		}
		if err := c.Time.apply(in.Time, "time"); err != nil {
			return err
		}
		if c.Count != old.Count {
			p.Bucket = 0
		}
		if c.Time != old.Time {
			p.Since = time.Now().UTC()
			p.Fired = time.Time{}
		}
		if reminder := p.Reminder; reminder != nil {
			reminder.Count = reminder.Count && c.Count == old.Count
			reminder.Time = reminder.Time && c.Time == old.Time
			if !reminder.Time && !reminder.Count {
				p.Reminder = nil
			}
		}
		if !c.Automatic || !c.Reminders {
			p.Reminder = nil
		}
		return nil
	})
}

func (s *Service) Dismiss(ctx context.Context, never bool) error {
	_, err := s.editRules(ctx, func(c *Settings, p *progress) error {
		p.Reminder = nil
		if never {
			c.Reminders = false
		}
		return nil
	})
	return err
}

func (s *Service) editRules(ctx context.Context, edit func(*Settings, *progress) error) (Settings, error) {
	s.rules.Lock()
	defer s.rules.Unlock()
	var cfg Settings
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var p progress
		var err error
		cfg, p, err = loadRules(ctx, tx)
		if err != nil {
			return err
		}
		if err := edit(&cfg, &p); err != nil {
			return err
		}
		return saveRules(ctx, tx, cfg, p)
	})
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.Index})
	}
	return cfg, err
}

func (p *progress) evaluate(c Settings, stats Stats, now time.Time) bool {
	var count, elapsed bool
	if c.Count.Enabled {
		bucket := stats.Unindexed / c.countStep()
		count = bucket > p.Bucket
		p.Bucket = bucket
	}
	if c.Time.Enabled {
		if stats.LastIndexedAt == nil && p.Since.IsZero() {
			p.Since = now
		}
		due := p.timeDue(c, stats)
		elapsed = due != nil && !now.Before(*due)
		if elapsed {
			p.Fired = now
		}
	}
	if stats.Pending == 0 {
		p.Reminder = nil
	}
	if c.Reminders && (count && c.Count.Remind || elapsed && c.Time.Remind) {
		r := &Reminder{At: now, Count: count && c.Count.Remind, Time: elapsed && c.Time.Remind}
		if p.Reminder != nil {
			r.Count = r.Count || p.Reminder.Count
			r.Time = r.Time || p.Reminder.Time
		}
		p.Reminder = r
	}
	return count && c.Count.Background || elapsed && c.Time.Background
}

// CheckRules coalesces changes on the library maintenance tick. Never
// publish a job while holding the SQLite writer.
func (s *Service) CheckRules(ctx context.Context, now time.Time) error {
	if s.models.Current("text").ID == "" {
		return nil
	}
	s.rules.Lock()
	defer s.rules.Unlock()
	c, p, err := s.rulesSnapshot(ctx)
	if err != nil || !c.Automatic || !c.Count.Enabled && !c.Time.Enabled {
		return err
	}
	stats, err := s.Stats(ctx)
	if err != nil {
		return err
	}
	previous := p
	background := p.evaluate(c, stats, now.UTC())
	if p == previous {
		return nil
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error { return saveProgress(ctx, tx, p) }); err != nil {
		return err
	}
	if p.Reminder != previous.Reminder || p.Since != previous.Since || p.Fired != previous.Fired {
		s.bus.Publish(events.Change{Topic: events.Index})
	}
	if background {
		if _, err := s.Automatic(ctx, Request{All: true}); err != nil {
			return errors.Join(err, s.db.Write(ctx, func(tx *sql.Tx) error { return saveProgress(ctx, tx, previous) }))
		}
	}
	return nil
}
