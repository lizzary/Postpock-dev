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
	// Track which thresholds produced the local progress. A rule may
	// have changed while this disk was detached.
	CountRule, TimeRule Rule
}

func loadSettings(ctx context.Context, tx *sql.Tx) (Settings, error) {
	cfg := Settings{Automatic: true, Reminders: true, Count: Rule{Every: 10, Remind: true}, Time: Rule{Every: 168, Remind: true}}
	var data string
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT value FROM settings WHERE key='index'), '{}')").Scan(&data); err != nil {
		return cfg, err
	}
	err := json.Unmarshal([]byte(data), &cfg)
	return cfg, err
}

func loadProgress(ctx context.Context, tx *sql.Tx, cfg Settings) (progress, error) {
	state := progress{CountRule: cfg.Count, TimeRule: cfg.Time}
	var data string
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT value FROM app_state WHERE key='indexRules'), '{}')").Scan(&data); err != nil {
		return state, err
	}
	err := json.Unmarshal([]byte(data), &state)
	return state, err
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
	owner := s.ruleOwner()
	if owner != s {
		cfg, err = s.Settings(ctx)
		if err != nil {
			return
		}
	}
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		if owner == s {
			cfg, err = loadSettings(ctx, tx)
			if err != nil {
				return err
			}
		}
		p, err = loadProgress(ctx, tx, cfg)
		return err
	})
	return
}

func (s *Service) Settings(ctx context.Context) (cfg Settings, err error) {
	err = s.ruleOwner().db.Read(ctx, func(tx *sql.Tx) error {
		cfg, err = loadSettings(ctx, tx)
		return err
	})
	return
}

func (s *Service) Overview(ctx context.Context) (Overview, error) {
	cfg, p, err := s.rulesSnapshot(ctx)
	if err != nil {
		return Overview{}, err
	}
	p.align(cfg, time.Now().UTC())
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
	return s.ruleOwner().editRules(ctx, func(c *Settings) error {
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
		return nil
	})
}

func (p *progress) align(c Settings, now time.Time) {
	if p.CountRule != c.Count {
		p.Bucket = 0
	}
	if p.TimeRule != c.Time {
		p.Since = now
		p.Fired = time.Time{}
	}
	if !c.Automatic || !c.Reminders {
		p.Reminder = nil
	} else if p.Reminder != nil && (p.CountRule != c.Count || p.TimeRule != c.Time) {
		r := *p.Reminder
		r.Count = r.Count && c.Count == p.CountRule
		r.Time = r.Time && c.Time == p.TimeRule
		if r.Count || r.Time {
			p.Reminder = &r
		} else {
			p.Reminder = nil
		}
	}
	p.CountRule, p.TimeRule = c.Count, c.Time
}

func (s *Service) Dismiss(ctx context.Context, never bool) error {
	if never {
		_, err := s.Update(ctx, Patch{Reminders: new(false)})
		if err != nil || s.ruleOwner() == s {
			return err
		}
	}
	s.rules.Lock()
	defer s.rules.Unlock()
	cfg, p, err := s.rulesSnapshot(ctx)
	if err != nil || p.Reminder == nil {
		return err
	}
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		p.align(cfg, time.Now().UTC())
		p.Reminder = nil
		return saveProgress(ctx, tx, p)
	})
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.Index})
	}
	return err
}

func (s *Service) editRules(ctx context.Context, edit func(*Settings) error) (Settings, error) {
	s.rules.Lock()
	defer s.rules.Unlock()
	var cfg Settings
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var err error
		cfg, err = loadSettings(ctx, tx)
		if err != nil {
			return err
		}
		p, err := loadProgress(ctx, tx, cfg)
		if err != nil {
			return err
		}
		if err := edit(&cfg); err != nil {
			return err
		}
		p.align(cfg, time.Now().UTC())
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
	if err != nil {
		return err
	}
	previous := p
	p.align(c, now.UTC())
	background := false
	if c.Automatic && (c.Count.Enabled || c.Time.Enabled) {
		stats, err := s.Stats(ctx)
		if err != nil {
			return err
		}
		background = p.evaluate(c, stats, now.UTC())
	}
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
