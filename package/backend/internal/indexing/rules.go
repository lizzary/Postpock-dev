package indexing

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"postpock/internal/events"
	"postpock/internal/settings"
	"postpock/internal/tasks"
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

// Schedule tells when each of the two rules acts next.
type Schedule struct {
	NextCount int        `json:"nextCount"`
	TimeDueAt *time.Time `json:"timeDueAt"`
}

// Bucket is the multiple of the count that was last reached. It follows the
// count down as well as up, and a bulk change crossing several of them records
// only the final one. The time rule uses wall-clock UTC so a restart or local
// daylight saving change cannot shorten the interval.
type progress struct {
	Bucket   int
	Since    time.Time // when the time rule was set, for a library that was never indexed
	Checked  time.Time // when the time rule was last due, whatever it found
	Reminder *Reminder
	// Track which thresholds produced the local progress. A rule may
	// have changed while this disk was detached.
	CountRule, TimeRule Rule
}

// The interval starts with the last index and again with every check.
func (p progress) due(c Settings, indexed *time.Time) *time.Time {
	since := p.Since
	if indexed != nil {
		since = *indexed
	}
	if p.Checked.After(since) {
		since = p.Checked
	}
	if since.IsZero() {
		return nil
	}
	return new(since.Add(time.Duration(c.Time.Every) * time.Hour))
}

// An unanswered reminder stays only while what it says is still true.
func (r *Reminder) current(c Settings, waiting int, indexed *time.Time) *Reminder {
	if r == nil {
		return nil
	}
	now := Reminder{r.At, r.Count && waiting >= c.Count.Every, r.Time && waiting > 0 && (indexed == nil || indexed.Before(r.At))}
	switch {
	case !now.Count && !now.Time:
		return nil
	case now != *r:
		return &now
	}
	return r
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
	if s.models.Current("text").ID == "" {
		p.Reminder = nil
	}
	stats, err := s.Stats(ctx)
	every := cfg.Count.Every
	return Overview{stats, cfg, p.Reminder.current(cfg, stats.Waiting, stats.LastIndexedAt), Schedule{
		NextCount: (stats.Waiting/every + 1) * every, TimeDueAt: p.due(cfg, stats.LastIndexedAt),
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
		p.Checked = time.Time{}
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

// A look at the library, compared with the one before. None of it is stored:
// after a restart no run was started for any post, so that an interrupted one
// is taken up again.
type look struct {
	models  selection
	rule    Rule
	posts   map[int64]waitingPost
	before  int // posts that were already waiting at the last look
	fresh   int // posts that no automatic run was started for
	indexed *time.Time
	// Whether an index job is at work, and whether a sync will submit one.
	indexing, syncing bool
}

// Started posts count again once they have changed. Until then a run that was
// canceled or failed must not be repeated over and over.
type waitingPost struct {
	text, notes int64 // revisions of the article and of the notes on its files
	started     bool
}

func (s *Service) look(ctx context.Context, c Settings) (*look, error) {
	at := &look{models: s.current(), rule: c.Count, posts: make(map[int64]waitingPost)}
	last := s.looked
	if last != nil && (last.models != at.models || last.rule != at.rule) {
		last = nil
	}
	s.mu.Lock()
	at.indexing = len(s.queued) > 0
	s.mu.Unlock()
	at.syncing = c.OnSync.Text && slices.ContainsFunc(s.queue.List(), func(v tasks.View) bool { return v.Type == "sync" && v.Finished == nil })
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT p.pk,p.text_revision,(SELECT coalesce(sum(note_revision),0) FROM files WHERE post_id=p.pk)"+
			postEntry+" WHERE "+waitingSQL, at.models.text.ID, at.models.image.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var post waitingPost
			if err := rows.Scan(&id, &post.text, &post.notes); err != nil {
				return err
			}
			if last == nil {
				at.before++
			} else if known, ok := last.posts[id]; ok {
				at.before++
				post.started = known.started && known.text == post.text && known.notes == post.notes
			}
			if !post.started {
				at.fresh++
			}
			at.posts[id] = post
		}
		if err := rows.Err(); err != nil {
			return err
		}
		at.indexed, err = lastIndexed(ctx, tx)
		return err
	})
	return at, err
}

// evaluate applies both rules and reports whether to index now. New work that
// arrives during an index job is considered as soon as that is done.
func (p *progress) evaluate(c Settings, at *look, now time.Time) (start bool) {
	var count, elapsed bool
	waiting := len(at.posts)
	// What is being indexed, or will be once a sync is done, needs no reminder.
	busy := at.indexing || at.syncing
	if every := c.Count.Every; c.Count.Enabled {
		// Posts that were indexed or deleted since the last look come first:
		// others may have taken their place without changing the total.
		p.Bucket = min(p.Bucket, at.before/every)
		if bucket := waiting / every; bucket > p.Bucket && !busy {
			p.Bucket, count = bucket, true
		}
		start = c.Count.Background && at.fresh >= every && !at.indexing
	}
	if c.Time.Enabled && !busy {
		if at.indexed == nil && p.Since.IsZero() {
			p.Since = now
		}
		if due := p.due(c, at.indexed); !now.Before(*due) {
			p.Checked, elapsed = now, waiting > 0
			start = start || elapsed && c.Time.Background
		}
	}
	p.Reminder = p.Reminder.current(c, waiting, at.indexed)
	count, elapsed = count && c.Count.Remind, elapsed && c.Time.Remind
	if c.Reminders && (count || elapsed) {
		if r := p.Reminder; r != nil {
			count, elapsed = count || r.Count, elapsed || r.Time
		}
		p.Reminder = &Reminder{now, count, elapsed}
	}
	return start
}

// CheckRules runs after every change of the library and its index, and on the
// maintenance tick. Never publish a job while holding the SQLite writer.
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
	previous, now := p, now.UTC()
	p.align(c, now)
	var at *look
	if c.Automatic && (c.Count.Enabled || c.Time.Enabled) {
		at, err = s.look(ctx, c)
		if err != nil {
			return err
		}
		if p.evaluate(c, at, now) {
			// Nothing is recorded on failure, and the next check tries again.
			if _, err := s.Automatic(ctx, Request{All: true}); err != nil {
				return err
			}
			for id, post := range at.posts {
				post.started = true
				at.posts[id] = post
			}
		}
	}
	s.looked = at
	if p == previous {
		return nil
	}
	if err := s.db.Write(ctx, func(tx *sql.Tx) error { return saveProgress(ctx, tx, p) }); err != nil {
		return err
	}
	if p.Reminder != previous.Reminder || p.Since != previous.Since || p.Checked != previous.Checked {
		s.bus.Publish(events.Change{Topic: events.Index})
	}
	return nil
}
