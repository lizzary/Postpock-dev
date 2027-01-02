package library

import (
	"context"
	"database/sql"
	"net/url"
	"regexp"
	"strings"

	"postpock/internal/connector"
)

type Platform struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Color       string           `json:"color"`
	Icon        *string          `json:"icon"`
	URL         *string          `json:"url"`
	AuthorURL   *string          `json:"authorUrl"`
	Position    int              `json:"position"`
	Builtin     bool             `json:"builtin"`
	Connectable bool             `json:"connectable"`
	DatabaseID  string           `json:"databaseId,omitempty"`
	Sources     []PlatformSource `json:"sources,omitempty"`
}

// Sources retain the actual mutation targets behind a single display entry.
type PlatformSource struct {
	DatabaseID string `json:"databaseId"`
	ID         string `json:"id"`
}

type PlatformInput struct {
	Name      *string `json:"name,omitempty"`
	Color     *string `json:"color,omitempty"`
	Icon      *string `json:"icon,omitempty"`
	URL       *string `json:"url,omitempty"`
	AuthorURL *string `json:"authorUrl,omitempty"`
}

var (
	hexColor    = regexp.MustCompile("^#[0-9A-Fa-f]{6}$")
	patternName = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
)

func website(value string) bool {
	if value == "" {
		return true
	}
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil &&
		!strings.ContainsAny(value, " \t\r\n\\{}")
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func changeText(old string, input *string) string {
	if input == nil {
		return old
	}
	return strings.TrimSpace(*input)
}

func changeOptional(old, input *string) *string {
	if input == nil {
		return old
	}
	return optionalText(strings.TrimSpace(*input))
}

func (p *Platform) apply(in PlatformInput) error {
	p.Name = changeText(p.Name, in.Name)
	p.Color = changeText(p.Color, in.Color)
	p.Icon = changeOptional(p.Icon, in.Icon)
	p.URL = changeOptional(p.URL, in.URL)
	p.AuthorURL = changeOptional(p.AuthorURL, in.AuthorURL)
	switch {
	case p.Name == "":
		return invalid("name")
	case !hexColor.MatchString(p.Color):
		return invalid("color")
	case p.Icon != nil && !patternName.MatchString(*p.Icon):
		return invalid("icon")
	case p.URL != nil && !website(*p.URL):
		return invalid("url")
	case p.AuthorURL != nil && (!strings.Contains(*p.AuthorURL, "{id}") || !website(strings.Replace(*p.AuthorURL, "{id}", "handle", 1))):
		return invalid("authorUrl")
	}
	return nil
}

func platforms(ctx context.Context, tx *sql.Tx) ([]Platform, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,name,color,NULLIF(icon,''),NULLIF(url,''),NULLIF(author_url,''),position,builtin
        FROM platforms ORDER BY position,pk`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Platform{}
	for rows.Next() {
		var p Platform
		if err := rows.Scan(&p.ID, &p.Name, &p.Color, &p.Icon, &p.URL, &p.AuthorURL, &p.Position, &p.Builtin); err != nil {
			return nil, err
		}
		_, p.Connectable = connector.Lookup(p.ID)
		list = append(list, p)
	}
	return list, rows.Err()
}

func (s *Service) Platforms(ctx context.Context) (list []Platform, err error) {
	err = s.db.Read(ctx, func(tx *sql.Tx) error {
		var e error
		list, e = platforms(ctx, tx)
		return e
	})
	return list, err
}

func (s *Service) CreatePlatform(ctx context.Context, in PlatformInput) (Platform, error) {
	return s.CreatePlatformWith(ctx, in, nil)
}

func (s *Service) CreatePlatformWith(ctx context.Context, in PlatformInput, onCreate func(*sql.Tx, string) error) (Platform, error) {
	p := Platform{ID: newID("platform"), Color: "#64748B"}
	if err := p.apply(in); err != nil {
		return Platform{}, err
	}
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO platforms(id,name,color,icon,url,author_url,position,builtin)
            SELECT ?,?,?,coalesce(?,''),coalesce(?,''),coalesce(?,''),coalesce(max(position),-1)+1,0 FROM platforms
            RETURNING position`, p.ID, p.Name, p.Color, p.Icon, p.URL, p.AuthorURL).Scan(&p.Position)
		if err == nil && onCreate != nil {
			return onCreate(tx, p.ID)
		}
		return err
	})
	if err == nil {
		s.changed(nil, nil)
	}
	return p, err
}

func (s *Service) UpdatePlatform(ctx context.Context, id string, in PlatformInput) (Platform, error) {
	if in == (PlatformInput{}) {
		return Platform{}, invalid("body")
	}
	var p Platform
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		list, err := platforms(ctx, tx)
		if err != nil {
			return err
		}
		for _, current := range list {
			if current.ID != id {
				continue
			}
			p = current
			if err := p.apply(in); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE platforms SET name=?,color=?,icon=coalesce(?,''),url=coalesce(?,''),author_url=coalesce(?,''),revision=revision+1 WHERE id=?`,
				p.Name, p.Color, p.Icon, p.URL, p.AuthorURL, p.ID)
			return err
		}
		return ErrNotFound
	})
	if err == nil {
		s.changed(nil, nil)
	}
	return p, err
}

func (s *Service) OrderPlatforms(ctx context.Context, ids []string) ([]Platform, error) {
	var list []Platform
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		current, err := platforms(ctx, tx)
		if err != nil {
			return err
		}
		if len(current) != len(ids) {
			return invalid("ids")
		}
		pending := make(map[string]Platform, len(current))
		for _, p := range current {
			pending[p.ID] = p
		}
		for i, id := range ids {
			p, ok := pending[id]
			if !ok {
				return invalid("ids")
			}
			delete(pending, id)
			if p.Position != i {
				if _, err := tx.ExecContext(ctx, "UPDATE platforms SET position=?,revision=revision+1 WHERE id=?", i, id); err != nil {
					return err
				}
				p.Position = i
			}
			list = append(list, p)
		}
		return nil
	})
	if err == nil {
		s.changed(nil, nil)
	}
	return list, err
}
