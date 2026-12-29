package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"strconv"
	"strings"

	"postpock/internal/filestore"
)

// SnapshotRecord contains only the information needed for diffs and media
// handling. Bodies, notes and keys stay in SQLite, including during restore.
type SnapshotRecord struct {
	Kind, ID, AuthorID, PlatformID, Name string
	Revision                             int64
	Files                                []filestore.File
	digest, contentDigest                string
	Empty                                bool
	unchanged                            bool
	lastViewedAt                         *int64
	documents                            map[string]*filestore.Document
}

func (r SnapshotRecord) Digest() string        { return r.digest }
func (r SnapshotRecord) ContentDigest() string { return r.contentDigest }

// Hash columns in a stable order, with separate framing for NULL and "".
// Reading a row never requires constructing an aggregate article object.
type rowDigest struct {
	SnapshotRecord
	h hash.Hash
}

func (d *rowDigest) add(value []byte) {
	var size [8]byte
	if value != nil {
		binary.LittleEndian.PutUint64(size[:], uint64(len(value))+1)
	}
	d.h.Write(size[:])
	d.h.Write(value)
}

func SnapshotRecords(ctx context.Context, tx *sql.Tx, visit func(SnapshotRecord) error) error {
	return snapshotRecordsFrom(ctx, tx, true, visit)
}

func snapshotRecordsFrom(ctx context.Context, tx *sql.Tx, live bool, visit func(SnapshotRecord) error) error {
	var order []*rowDigest
	byID := map[string]*rowDigest{}
	create := func(kind, id string) *rowDigest {
		d := &rowDigest{SnapshotRecord: SnapshotRecord{Kind: kind, ID: id}, h: sha256.New()}
		byID[id] = d
		order = append(order, d)
		return d
	}
	library := create("library", "library")
	library.Empty = true
	files := map[string]*rowDigest{}
	for _, table := range snapshotTables {
		query := "SELECT " + table.columns + " FROM " + table.name
		if live {
			query = "WITH source(" + table.columns + ") AS (" + strings.ReplaceAll(table.live, "live.", "main.") + ") SELECT " + table.columns + " FROM source"
		}
		columns := strings.Split(table.columns, ",")
		values := make([]sql.RawBytes, len(columns))
		dest := make([]any, len(columns))
		row := make(map[string]*sql.RawBytes, len(columns))
		for i, key := range columns {
			row[key] = &values[i]
			dest[i] = &values[i]
		}
		field := func(name string) string { return string(*row[name]) }
		var scanErr error
		number := func(name string) int64 {
			raw := *row[name]
			if raw == nil || scanErr != nil {
				return 0
			}
			var n int64
			n, scanErr = strconv.ParseInt(string(raw), 10, 64)
			return n
		}
		err := checkSnapshotRows(ctx, tx, query+" ORDER BY "+table.order, func(rows *sql.Rows) error {
			if err := rows.Scan(dest...); err != nil {
				return err
			}
			var d *rowDigest
			switch table.name {
			case "platforms":
				d = create("platform", field("id"))
				d.PlatformID, d.Name, d.Revision = d.ID, field("name"), number("revision")
				if number("builtin") == 0 || d.Revision != 1 {
					library.Empty = false
				}
			case "authors":
				d = create("author", field("id"))
				d.AuthorID, d.PlatformID, d.Name, d.Revision = d.ID, field("platform_id"), field("name"), number("revision")
				library.Empty = false
				library.add([]byte(d.ID))
				// Author ordering belongs to the library, not the individual author.
				*row["position"] = nil
			case "posts":
				d = create("post", field("id"))
				d.AuthorID, d.Name, d.Revision = field("author_id"), field("title"), number("revision")
			case "files":
				owner := field("post_id")
				if owner == "" {
					owner = field("author_id")
				}
				d = byID[owner]
				if d == nil {
					return invalid("fileOwner")
				}
				f := filestore.File{ID: field("id"), Name: field("name"), Extension: field("extension"), Size: number("size"), SampleHash: field("sample_hash"), CRC32: uint32(number("crc32"))}
				f.Kind, f.MIME, f.Width, f.Height, f.DurationMS = field("kind"), field("mime"), int(number("width")), int(number("height")), number("duration_ms")
				d.Files = append(d.Files, f)
				files[f.ID] = d
			case "post_keys":
				d = byID[field("post_id")]
			case "notes":
				d = files[field("file_id")]
			case "favorites":
				d = byID[field("post_id")]
				if d != nil && d.contentDigest == "" {
					d.contentDigest = hex.EncodeToString(d.h.Sum(nil))
				}
			case "view_prefs":
				library.Empty = false
				scope := field("scope")
				d = library
				if _, id, ok := strings.Cut(scope, "author:"); ok {
					d = byID[id]
				} else if id, ok := strings.CutPrefix(scope, "media:platform:"); ok {
					d = byID[id]
				}
				// Page settings are JSON in the business table. Ignore map ordering
				// for comparisons without converting long integers to floating point.
				var prefs map[string]any
				dec := json.NewDecoder(bytes.NewReader(*row["value"]))
				dec.UseNumber()
				if err := dec.Decode(&prefs); err != nil {
					return err
				}
				canonical, err := json.Marshal(prefs)
				if err != nil {
					return err
				}
				*row["value"] = canonical
			}
			if scanErr != nil {
				return scanErr
			}
			if d == nil {
				return fmt.Errorf("missing owner for %s row", table.name)
			}
			d.add([]byte(table.name))
			for _, v := range values {
				d.add(v)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("scan %s: %w", table.name, err)
		}
	}
	for _, d := range order {
		d.digest = hex.EncodeToString(d.h.Sum(nil))
		if d.contentDigest == "" {
			d.contentDigest = d.digest
		}
		if err := visit(d.SnapshotRecord); err != nil {
			return err
		}
	}
	return nil
}
