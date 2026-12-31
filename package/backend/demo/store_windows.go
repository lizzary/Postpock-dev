package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/sys/windows"
)

// The account, author list and scoped browser state form one encrypted snapshot.
// A partial list or failed sign-in must never replace the last good snapshot.
type snapshot struct {
	Platform  string
	Browser   string
	CheckedAt time.Time
	Account   account
	Authors   []author
	State     json.RawMessage
}

type connection struct {
	snapshot
	expired bool
	version string
}

type store struct{ *sql.DB }

func openStore(dir string) (*store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", filepath.Join(dir, "connections.sqlite")+"?_busy_timeout=5000&_secure_delete=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS connections (
		platform TEXT PRIMARY KEY,
		version TEXT NOT NULL,
		expired INTEGER NOT NULL DEFAULT 0,
		payload BLOB NOT NULL
	)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &store{db}, nil
}

func (s *store) load(id string) (*connection, error) {
	var row connection
	var encrypted []byte
	err := s.QueryRow("SELECT version, expired, payload FROM connections WHERE platform=?", id).
		Scan(&row.version, &row.expired, &encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := protect(encrypted, false)
	if err != nil {
		return nil, fmt.Errorf("当前 Windows 用户无法解密本地连接，请重新登录: %w", err)
	}
	defer clear(data)
	if json.Unmarshal(data, &row.snapshot) != nil || row.Platform != id || row.Account.ID == "" || len(row.State) == 0 {
		return nil, errors.New("本地连接数据损坏，请重新登录")
	}
	return &row, nil
}

func (s *store) save(next snapshot, previous *connection) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	defer clear(data)
	encrypted, err := protect(data, true)
	if err != nil {
		return fmt.Errorf("Windows 无法加密登录状态: %w", err)
	}
	if previous == nil {
		_, err = s.Exec(`INSERT INTO connections(platform, version, payload) VALUES(?, hex(randomblob(16)), ?)
			ON CONFLICT(platform) DO UPDATE SET version=excluded.version, payload=excluded.payload, expired=0`,
			next.Platform, encrypted)
		return err
	}
	// A refresh finishing after a disconnect or account switch must not restore the old session.
	res, err := s.Exec(`UPDATE connections SET version=hex(randomblob(16)), payload=?, expired=0
		WHERE platform=? AND version=?`, encrypted, next.Platform, previous.version)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("本次刷新期间连接已变化，结果已丢弃")
	}
	return nil
}

func (s *store) disconnect(id string) error {
	_, err := s.Exec("DELETE FROM connections WHERE platform=?", id)
	return err
}

// Use DPAPI in current-user scope. Neither browser state nor keys are written to a JSON file.
func protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || uint64(len(data)) > 1<<32-1 {
		return nil, errors.New("无效的数据长度")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	view := unsafe.Slice(out.Data, out.Size)
	defer clear(view)
	return bytes.Clone(view), nil
}
