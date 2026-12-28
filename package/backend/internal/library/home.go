package library

import (
	"context"
	"database/sql"
	"encoding/json"
)

type Home struct {
	Platforms []Platform      `json:"platforms"`
	Authors   []Author        `json:"authors"`
	View      json.RawMessage `json:"view"`
	LastPost  *PostSummary    `json:"lastPost"`
	Overview  Overview        `json:"overview"`
}

type Overview struct {
	AuthorCount int   `json:"authorCount"`
	PostCount   int   `json:"postCount"`
	FileCount   int   `json:"fileCount"`
	Bytes       int64 `json:"bytes"`
}

func (s *Service) Home(ctx context.Context) (Home, error) {
	var home Home
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		if home.Platforms, err = platforms(ctx, tx); err != nil {
			return err
		}
		if home.Authors, err = authors(ctx, tx, "", ""); err != nil {
			return err
		}
		if home.View, err = view(ctx, tx, "home"); err != nil {
			return err
		}
		home.LastPost, err = lastPost(ctx, tx)
		return err
	})
	home.Overview.AuthorCount = len(home.Authors)
	for _, a := range home.Authors {
		home.Overview.PostCount += a.PostCount
		home.Overview.FileCount += a.FileCount
		home.Overview.Bytes += a.Bytes
	}
	return home, err
}
