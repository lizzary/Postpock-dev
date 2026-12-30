// Package stats derives activity and storage reports from the open library.
package stats

import (
	"context"
	"database/sql"
	"math"
	"os"
	"sync"
	"time"

	"postpock/internal/events"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/store"
)

type Service struct {
	db          *store.DB
	root        *os.Root
	bus         *events.Bus
	historySize func(context.Context) (int64, error)
	now         func() time.Time

	mu         sync.Mutex
	indexBytes int64
	measuredAt time.Time
}

func New(db *store.DB, root *os.Root, bus *events.Bus, historySize func(context.Context) (int64, error)) *Service {
	return &Service{db: db, root: root, bus: bus, historySize: historySize, now: time.Now}
}

func (s *Service) Usage(ctx context.Context, seconds int) error {
	if seconds < 1 {
		return library.InvalidField("seconds")
	}
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO activity_days(day,seconds) VALUES(local_date(?),?)
			ON CONFLICT(day) DO UPDATE SET seconds=seconds+excluded.seconds`, s.now().UnixMilli(), min(seconds, 120))
		return err
	})
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.Stats})
	}
	return err
}

type Day struct {
	Day       string `json:"day"`
	PostCount int    `json:"postCount"`
	FileCount int    `json:"fileCount"`
	Bytes     int64  `json:"bytes"`
	Seconds   int64  `json:"seconds"`
	Views     int64  `json:"views"`
}

type Snapshot struct {
	DatabaseID string    `json:"databaseId,omitempty"`
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Overview struct {
	Days              []Day      `json:"days"`
	Snapshots         []Snapshot `json:"snapshots"`
	Space             Disk       `json:"space"`
	FreeBytes         uint64     `json:"freeBytes"`
	AverageDailyBytes float64    `json:"averageDailyBytes"`
}

func (s *Service) Overview(ctx context.Context) (Overview, error) {
	return s.overview(ctx, s.now().Local().Format(time.DateOnly))
}

func (s *Service) overview(ctx context.Context, today string) (Overview, error) {
	out := Overview{Snapshots: []Snapshot{}}
	var live map[string]bool
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		if err := out.calendar(ctx, tx, today); err != nil {
			return err
		}
		var err error
		live, err = originals(ctx, tx)
		if err != nil {
			return err
		}
		out.Space.Index, err = s.indexSize(ctx, tx)
		return err
	})
	if err != nil {
		return Overview{}, err
	}
	out.Space.Snapshots, err = s.historySize(ctx)
	if err != nil {
		return Overview{}, err
	}
	if err := out.Space.measure(ctx, s.root, live); err != nil {
		return Overview{}, err
	}
	out.FreeBytes, err = host.FreeSpace(s.root.Name())
	return out, err
}

func (o *Overview) calendar(ctx context.Context, tx *sql.Tx, today string) error {
	first := today
	rows, err := tx.QueryContext(ctx, `SELECT id,name,created_at FROM snapshots WHERE hidden=0 ORDER BY created_at,id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var snap Snapshot
		var ms int64
		if err := rows.Scan(&snap.ID, &snap.Name, &ms); err != nil {
			return err
		}
		snap.CreatedAt = time.UnixMilli(ms)
		first = min(first, snap.CreatedAt.Format(time.DateOnly))
		o.Snapshots = append(o.Snapshots, snap)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Aggregate files first so a post with several attachments counts once,
	// and posts without attachments still contribute to the archive history.
	rows, err = tx.QueryContext(ctx, `WITH daily(day,posts,files,bytes,seconds,views) AS (
		SELECT local_date(p.archived_at),1,coalesce(f.n,0),coalesce(f.bytes,0),0,0
		FROM posts p LEFT JOIN (
			SELECT f.post_id,count(*) n,sum(f.size) bytes FROM files f WHERE `+library.ArticleFileSQL+` GROUP BY f.post_id
		) f ON p.pk=f.post_id
		UNION ALL SELECT day,0,0,0,seconds,views FROM activity_days
	)
	SELECT day,sum(posts),sum(files),sum(bytes),sum(seconds),sum(views)
	FROM daily WHERE day<=? GROUP BY day`, today)
	if err != nil {
		return err
	}
	defer rows.Close()
	days := map[string]Day{}
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Day, &d.PostCount, &d.FileCount, &d.Bytes, &d.Seconds, &d.Views); err != nil {
			return err
		}
		first = min(first, d.Day)
		days[d.Day] = d
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Iterate date labels, not 24-hour periods in a zone with DST.
	start, err := time.Parse(time.DateOnly, first)
	if err != nil {
		return err
	}
	for d := start; ; d = d.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := d.Format(time.DateOnly)
		day := days[key]
		day.Day = key
		o.Days = append(o.Days, day)
		if key == today {
			break
		}
	}
	o.growth()
	return nil
}

func (o *Overview) growth() {
	var growth int64
	for _, day := range o.Days[max(0, len(o.Days)-90):] {
		growth += day.Bytes
	}
	o.AverageDailyBytes = float64(growth) / 90
}

type Page struct {
	Number int
	Size   int
}

func (p Page) bounds() (int, int, error) {
	if p.Size == 0 {
		p.Size = 50
	}
	if p.Number == 0 {
		p.Number = 1
	}
	if p.Size < 1 || p.Size > 200 {
		return 0, 0, library.InvalidField("pageSize")
	}
	if p.Number < 1 || p.Number > math.MaxInt/p.Size {
		return 0, 0, library.InvalidField("page")
	}
	return (p.Number - 1) * p.Size, p.Size, nil
}

type Archive struct {
	DatabaseID string    `json:"databaseId,omitempty"`
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	CoverID    *string   `json:"coverId"`
	AuthorID   string    `json:"authorId"`
	AuthorName string    `json:"authorName"`
	PlatformID string    `json:"platformId"`
	ArchivedAt time.Time `json:"archivedAt"`
	FileCount  int       `json:"fileCount"`
	Bytes      int64     `json:"bytes"`
}

type PostPage struct {
	Total int       `json:"total"`
	Posts []Archive `json:"posts"`
}

func (s *Service) Day(ctx context.Context, day string, page Page) (PostPage, error) {
	return Collection{Services: []*Service{s}}.Day(ctx, day, page)
}

func (c Collection) Day(ctx context.Context, day string, page Page) (PostPage, error) {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil || date.Year() == 0 {
		return PostPage{}, library.InvalidField("day")
	}
	offset, limit, err := page.bounds()
	if err != nil {
		return PostPage{}, err
	}
	if len(c.Services) == 1 {
		return c.Services[0].day(ctx, day, offset, limit)
	}
	return c.mergedDay(ctx, day, offset, limit)
}

func (s *Service) day(ctx context.Context, day string, offset, limit int) (PostPage, error) {
	out := PostPage{Posts: []Archive{}}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM posts WHERE local_date(archived_at)=?`, day).Scan(&out.Total); err != nil {
			return err
		}
		if offset >= out.Total {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.title,`+library.PostCoverSQL+`,a.id,a.name,pl.id,p.archived_at,count(f.pk),coalesce(sum(f.size),0)
			FROM posts p JOIN authors a ON p.author_id=a.pk JOIN platforms pl ON pl.pk=a.platform_id
			LEFT JOIN files f ON f.post_id=p.pk AND `+library.ArticleFileSQL+`
			WHERE local_date(p.archived_at)=? GROUP BY p.pk ORDER BY p.archived_at DESC,p.id DESC LIMIT ? OFFSET ?`, day, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var post Archive
			var ms int64
			if err := rows.Scan(&post.ID, &post.Title, &post.CoverID, &post.AuthorID, &post.AuthorName, &post.PlatformID, &ms, &post.FileCount, &post.Bytes); err != nil {
				return err
			}
			post.ArchivedAt = time.UnixMilli(ms)
			out.Posts = append(out.Posts, post)
		}
		return rows.Err()
	})
	return out, err
}
