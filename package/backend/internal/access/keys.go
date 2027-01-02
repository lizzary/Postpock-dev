package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"postpock/internal/events"
	"postpock/internal/library"
	"postpock/internal/store"
)

const (
	PlatformRead    = "platform.read"
	PlatformCreate  = "platform.create"
	PlatformEdit    = "platform.edit"
	PlatformDelete  = "platform.delete"
	AuthorRead      = "author.read"
	AuthorCreate    = "author.create"
	AuthorEdit      = "author.edit"
	AuthorDelete    = "author.delete"
	PostRead        = "post.read"
	PostCreate      = "post.create"
	PostEditInfo    = "post.editInfo"
	PostEditContent = "post.editContent"
	PostDelete      = "post.delete"
	Export          = "export"
)

var permissions = []string{
	PlatformRead, PlatformCreate, PlatformEdit, PlatformDelete,
	AuthorRead, AuthorCreate, AuthorEdit, AuthorDelete,
	PostRead, PostCreate, PostEditInfo, PostEditContent, PostDelete, Export,
}

type Key struct {
	scopes      map[string]queryScope
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Suffix      string     `json:"suffix"`
	Permissions []string   `json:"permissions"`
	PlatformIDs []string   `json:"platformIds"`
	AuthorIDs   []string   `json:"authorIds"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	// Where the platforms are selected, in the form of Platform.Sources. Built-in
	// ones share their ID, which alone cannot tell several open libraries apart.
	Sources []library.PlatformSource `json:"sources,omitempty"`
}

type Issued struct {
	Key
	Secret string `json:"secret"`
}

type KeyInput struct {
	Name        *string   `json:"name"`
	Permissions *[]string `json:"permissions"`
	PlatformIDs *[]string `json:"platformIds"`
	AuthorIDs   *[]string `json:"authorIds"`
}

func (k Key) Can(permission string) bool {
	return slices.Contains(k.Permissions, permission)
}

type Keys struct {
	attached []*store.DB
	db       *store.DB
	bus      *events.Bus
}

func NewKeys(db *store.DB, bus *events.Bus) *Keys {
	return &Keys{db: db, bus: bus}
}

const keyQuery = `SELECT id,name,suffix,permissions,scope,created_at,last_used_at FROM mcp_keys`

func scanKey(row interface{ Scan(...any) error }) (Key, error) {
	var key Key
	var permissions, scope []byte
	var created int64
	var used sql.NullInt64
	if err := row.Scan(&key.ID, &key.Name, &key.Suffix, &permissions, &scope, &created, &used); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Key{}, library.ErrNotFound
		}
		return Key{}, err
	}
	if err := json.Unmarshal(permissions, &key.Permissions); err != nil {
		return Key{}, err
	}
	if err := json.Unmarshal(scope, &key.scopes); err != nil {
		return Key{}, err
	}
	key.CreatedAt = time.UnixMilli(created)
	if used.Valid {
		key.LastUsedAt = new(time.UnixMilli(used.Int64))
	}
	return key, nil
}

func (s *Keys) List(ctx context.Context) ([]Key, error) {
	list := []Key{}
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, keyQuery+" ORDER BY pk")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			k, err := scanKey(rows)
			if err != nil {
				return err
			}
			list = append(list, k)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if err := s.resolve(ctx, &list[i], KeyInput{}); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (in KeyInput) validate() error {
	if in == (KeyInput{}) {
		return library.InvalidField("body")
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || utf8.RuneCountInString(*in.Name) > 128 {
			return library.InvalidField("name")
		}
	}
	if in.Permissions != nil {
		seen := map[string]bool{}
		for _, p := range *in.Permissions {
			if seen[p] || !slices.Contains(permissions, p) {
				return library.InvalidField("permissions")
			}
			seen[p] = true
		}
	}
	return nil
}

// Create, edit and rotate the credential and its scope in a single commit.
// The plaintext is kept out of Key, even for the code path that lists keys.
func (s *Keys) Save(ctx context.Context, id string, in KeyInput, rotate bool) (Issued, error) {
	create := id == ""
	if create && in.Name == nil {
		return Issued{}, library.InvalidField("name")
	}
	if !rotate || create {
		if err := in.validate(); err != nil {
			return Issued{}, err
		}
	}
	var out Issued
	var digest []byte
	if create || rotate {
		var random [32]byte
		rand.Read(random[:])
		out.Secret = "ppk_" + base64.RawURLEncoding.EncodeToString(random[:])
		sum := sha256.Sum256([]byte(out.Secret))
		digest = sum[:]
		out.Suffix = out.Secret[len(out.Secret)-4:]
	}
	if create {
		id = "key_" + ulid.Make().String()
	}
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var permissions *string
		if in.Permissions != nil {
			data, err := json.Marshal(*in.Permissions)
			if err != nil {
				return err
			}
			permissions = new(string(data))
		}
		var pk int64
		var err error
		switch {
		case create:
			err = tx.QueryRowContext(ctx, `INSERT INTO mcp_keys(id,name,digest,suffix,permissions,created_at)
				VALUES(?,?,?,?,coalesce(?,'[]'),?) RETURNING pk`, id, in.Name, digest, out.Suffix, permissions, time.Now().UnixMilli()).Scan(&pk)
		case rotate:
			err = tx.QueryRowContext(ctx, "UPDATE mcp_keys SET digest=?,suffix=?,last_used_at=NULL WHERE id=? RETURNING pk", digest, out.Suffix, id).Scan(&pk)
		default:
			err = tx.QueryRowContext(ctx, `UPDATE mcp_keys SET name=coalesce(?,name),permissions=coalesce(?,permissions)
				WHERE id=? RETURNING pk`, in.Name, permissions, id).Scan(&pk)
		}
		if errors.Is(err, sql.ErrNoRows) {
			return library.ErrNotFound
		}
		if err != nil {
			return err
		}
		out.Key, err = scanKey(tx.QueryRowContext(ctx, keyQuery+" WHERE pk=?", pk))
		if err != nil {
			return err
		}
		if err := s.resolve(ctx, &out.Key, in); err != nil {
			return err
		}
		if in.PlatformIDs != nil || in.AuthorIDs != nil {
			return out.saveScope(ctx, tx)
		}
		return nil
	})
	if err != nil {
		return Issued{}, err
	}
	s.bus.Publish(events.Change{Topic: events.MCPKeys})
	return out, nil
}

func (s *Keys) Delete(ctx context.Context, id string) error {
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var pk int64
		err := tx.QueryRowContext(ctx, "DELETE FROM mcp_keys WHERE id=? RETURNING pk", id).Scan(&pk)
		if errors.Is(err, sql.ErrNoRows) {
			return library.ErrNotFound
		}
		return err
	})
	if err == nil {
		s.bus.Publish(events.Change{Topic: events.MCPKeys})
	}
	return err
}

// Use the read pool for routine requests. Concurrent users of the same key
// can race to refresh it, so repeat the time and digest checks in the write.
func (s *Keys) Authenticate(ctx context.Context, secret string) (Key, error) {
	sum := sha256.Sum256([]byte(secret))
	var key Key
	err := s.db.Read(ctx, func(tx *sql.Tx) error {
		var err error
		key, err = scanKey(tx.QueryRowContext(ctx, keyQuery+" WHERE digest=?", sum[:]))
		return err
	})
	if errors.Is(err, library.ErrNotFound) {
		return Key{}, ErrUnauthorized
	}
	if err != nil {
		return Key{}, err
	}
	if err := s.resolve(ctx, &key, KeyInput{}); err != nil {
		return Key{}, err
	}
	now := time.Now()
	if key.LastUsedAt != nil && now.Sub(*key.LastUsedAt) < time.Minute {
		return key, nil
	}
	var changed int64
	err = s.db.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE mcp_keys SET last_used_at=? WHERE digest=? AND
			(last_used_at IS NULL OR last_used_at<=?)`, now.UnixMilli(), sum[:], now.Add(-time.Minute).UnixMilli())
		if err != nil {
			return err
		}
		changed, err = result.RowsAffected()
		return err
	})
	if err != nil {
		return Key{}, err
	}
	if changed != 0 {
		s.bus.Publish(events.Change{Topic: events.MCPKeys})
	}
	return key, nil
}
