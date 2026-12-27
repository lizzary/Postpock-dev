package store

import (
	"database/sql"
	"fmt"
	"strings"

	"golang.org/x/sys/cpu"
)

// CheckExtensions runs before opening any user files, including when the
// configured library is unavailable.
func CheckExtensions() error {
	db, err := sql.Open(driverName, ":memory:")
	if err != nil {
		return fmt.Errorf("open SQLite for extension check: %w", err)
	}
	defer db.Close()
	var fts, vec string
	var pages int
	err = db.QueryRow(`SELECT fts5_source_id(), vec1_info(), (SELECT count(*) FROM dbstat)`).Scan(&fts, &vec, &pages)
	if err != nil {
		return fmt.Errorf("SQLite requires cgo and build tags sqlite_fts5,sqlite_vec1,sqlite_dbstat: %w", err)
	}
	if cpu.X86.HasAVX2 && !strings.Contains(vec, "AVX2") {
		return fmt.Errorf("SQLite vec1 lacks AVX2 on an AVX2-capable CPU: %s", vec)
	}
	return nil
}
