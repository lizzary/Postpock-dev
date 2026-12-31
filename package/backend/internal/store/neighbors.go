package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
)

// Keep the default search scope contiguous for vec1 metadata filtering.
const (
	FieldTitle = iota + 1
	FieldBody
	FieldNote
	FieldFilename
	FieldDocument
)

func VectorBytes(values []float32) []byte {
	b := make([]byte, 0, 4*len(values))
	for _, f := range values {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(f))
	}
	return b
}

type Vector struct {
	Model     string
	Values    []float32
	Threshold float32
}

type Neighbor struct {
	Chunk, Post, File, Author int64
	AtMS                      *int64
	Field                     int
	Score                     float32
}

// Nearest streams the flat cosine index in distance order. K only sizes
// the first block. Stopping at a fixed K before filtering by multiple
// authors or grouping chunks by post would silently lose valid matches.
// Request fields [first,last] for text or [0,0] for images.
func (v Vector) Nearest(ctx context.Context, tx *sql.Tx, author int64, first, last int, visit func(Neighbor) bool) error {
	table := "vec_" + v.Model
	text := first != 0
	if text && !slices.Contains(TextVectorTables[:], table) || !text && !slices.Contains(ImageVectorTables[:], table) {
		return fmt.Errorf("invalid vector table %q", table)
	}
	args := []any{VectorBytes(v.Values)}
	// Each subsequent streaming block rebuilds the heap of remaining
	// candidates. A larger first block amortizes this for long documents
	// and selective scopes without cutting off results.
	from := table + `(?, '{"K":2048,"streaming":1}') v`
	query := "SELECT v.distance,v.author_id,i.file_id,nullif(i.at_ms,-1) FROM " + from +
		" CROSS JOIN image_sources i ON i.pk=v.rowid WHERE 1"
	if text {
		query = "SELECT v.distance,v.author_id,c.pk,c.post_id,coalesce(c.file_id,0),v.field,c.at_ms FROM " + from +
			" CROSS JOIN text_chunks c ON c.pk=v.rowid WHERE v.field BETWEEN ? AND ?"
		args = append(args, first, last)
	}
	if author != 0 {
		query += " AND v.author_id=?"
		args = append(args, author)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY v.distance", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var n Neighbor
	var distance float64
	dest := []any{&distance, &n.Author, &n.File, &n.AtMS}
	if text {
		dest = []any{&distance, &n.Author, &n.Chunk, &n.Post, &n.File, &n.Field, &n.AtMS}
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		n.Score = min(float32(1-distance), 1)
		if n.Score < v.Threshold || !visit(n) {
			break
		}
	}
	return rows.Err()
}
