package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type Home struct {
	Platforms    []Platform      `json:"platforms"`
	Authors      []Author        `json:"authors"`
	AuthorOrders json.RawMessage `json:"authorOrders"`
	View         json.RawMessage `json:"view"`
	LastPost     *PostSummary    `json:"lastPost"`
	LastViewedAt *time.Time      `json:"lastViewedAt"`
	Overview     Overview        `json:"overview"`
}

type Overview struct {
	AuthorCount   int   `json:"authorCount"`
	PostCount     int   `json:"postCount"`
	WeekPostCount int   `json:"weekPostCount"`
	FileCount     int   `json:"fileCount"`
	Bytes         int64 `json:"bytes"`
}

func (s *Service) Home(ctx context.Context) (Home, error) {
	return s.home(ctx, true)
}

func (s *Service) home(ctx context.Context, localView bool) (Home, error) {
	var home Home
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		if home.Platforms, err = platforms(ctx, tx); err != nil {
			return err
		}
		if home.Authors, err = authors(ctx, tx, "", ""); err != nil {
			return err
		}
		if localView {
			// Switching order is immediate, even offline. Keep the manual order
			// in the view separate from each complete list of author IDs.
			var orders []byte
			if err = tx.QueryRowContext(ctx, `SELECT json_object(
			'recent',json_group_array(a.id ORDER BY p.position,`+AuthorLatestSQL+` DESC,`+AuthorPositionSQL+`),
			'posts',json_group_array(a.id ORDER BY p.position,`+AuthorPostCountSQL+` DESC,`+AuthorPositionSQL+`),
			'name',json_group_array(a.id ORDER BY p.position,a.name COLLATE NOCASE,`+AuthorPositionSQL+`))
			FROM authors a JOIN platforms p ON a.platform_id=p.pk`).Scan(&orders); err != nil {
				return err
			}
			home.AuthorOrders = orders
			if home.View, err = view(ctx, tx, "home"); err != nil {
				return err
			}
		}
		if home.LastPost, home.LastViewedAt, err = lastPost(ctx, tx); err != nil {
			return err
		}
		now := s.now()
		monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, now.Location())
		return tx.QueryRowContext(ctx, "SELECT count(*) FROM posts WHERE archived_at>=? AND archived_at<=?",
			monday.UnixMilli(), now.UnixMilli()).Scan(&home.Overview.WeekPostCount)
	})
	home.Overview.AuthorCount = len(home.Authors)
	for _, a := range home.Authors {
		home.Overview.PostCount += a.PostCount
		home.Overview.FileCount += a.FileCount
		home.Overview.Bytes += a.Bytes
	}
	return home, err
}
