package zipstream

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"math"
	"strings"
	"testing"
	"time"
)

type memoryFile struct{ io.ReadSeeker }

func (memoryFile) Close() error { return nil }

func TestSeekAndRead(t *testing.T) {
	contents := []string{"第一个\n", "", "", "# 文章\n", "", strings.Repeat("xyz", 123)}
	entries := []Entry{
		{Name: "中文/海の絵.txt", FileID: "first"},
		{Name: "a/空.txt", FileID: "empty"},
		{Name: "access/"},
		{Name: "中文/文章.md"},
		{Name: "empty.md"},
		{Name: "last.bin", FileID: "last"},
	}
	when := time.Date(2025, 12, 3, 13, 14, 15, 0, time.Local)
	originals := make(map[string]string)
	for i, s := range contents {
		e := &entries[i]
		e.Modified = when
		if e.FileID != "" {
			e.Size, e.CRC32 = int64(len(s)), crc32.ChecksumIEEE([]byte(s))
			originals[e.FileID] = s
		} else if !e.IsDir() {
			e.SetData([]byte(s))
		}
	}
	a, err := New(entries)
	if err != nil {
		t.Fatal(err)
	}
	open := func(id string) (io.ReadSeekCloser, error) {
		if _, ok := originals[id]; !ok {
			t.Fatalf("opening generated entry %q", id)
		}
		return memoryFile{strings.NewReader(originals[id])}, nil
	}
	reader := a.Reader(open)
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil || int64(len(data)) != a.Size() {
		t.Fatal(err, len(data), a.Size())
	}
	z, err := zip.NewReader(bytes.NewReader(data), a.Size())
	if err != nil || len(z.File) != len(entries) {
		t.Fatal(err, z)
	}
	for i, f := range z.File {
		if f.Name != entries[i].Name || f.Flags&(1<<11) == 0 || f.Method != zip.Store || !f.Modified.Equal(when) {
			t.Fatal(f.FileHeader)
		}
		if f.FileInfo().IsDir() != entries[i].IsDir() || (f.ExternalAttrs&0x10 != 0) != entries[i].IsDir() {
			t.Fatal(f.FileHeader)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || string(got) != contents[i] {
			t.Fatalf("entry %d: %v, %q", i, err, got)
		}
	}
	for i := len(data); i >= 0; i-- {
		if pos, err := reader.Seek(int64(i-len(data)), io.SeekEnd); err != nil || pos != int64(i) {
			t.Fatal(pos, err)
		}
		tail, err := io.ReadAll(reader)
		if err != nil || !bytes.Equal(tail, data[i:]) {
			t.Fatalf("resume at %d: %v", i, err)
		}
	}
	if _, err := reader.Seek(-1, io.SeekStart); err == nil {
		t.Fatal("negative seek")
	}
}

func TestMissingAndShortOriginals(t *testing.T) {
	for _, tc := range []struct {
		size    int64
		missing bool
		want    error
	}{{0, true, fs.ErrNotExist}, {5, true, fs.ErrNotExist}, {5, false, io.ErrUnexpectedEOF}} {
		a, err := New([]Entry{{Name: "x", Size: tc.size}})
		if err != nil {
			t.Fatal(err)
		}
		r := a.Reader(func(id string) (io.ReadSeekCloser, error) {
			if tc.missing {
				return nil, fs.ErrNotExist
			}
			return memoryFile{strings.NewReader("xx")}, nil
		})
		n, err := io.Copy(io.Discard, r)
		if !errors.Is(err, tc.want) || n >= a.directory || !errors.Is(r.Close(), tc.want) {
			t.Fatal(n, err)
		}
	}
}

func TestInvalidEntries(t *testing.T) {
	for _, e := range []Entry{
		{Name: "/x"}, {Name: "a/../x"}, {Name: "..\\x"}, {Name: "."},
		{Name: strings.Repeat("x", 65536)}, {Name: "x", Size: math.MaxInt64},
		{Name: "/"}, {Name: "./"}, {Name: "a//"}, {Name: "a/../"},
		{Name: "a/", FileID: "file"}, {Name: "a/", Data: []byte{}}, {Name: "a/", Size: 1},
		{Name: "a/", CRC32: 1}, {Name: "a.md", Data: []byte("x"), Size: 2},
	} {
		if _, err := New([]Entry{e}); err == nil {
			t.Fatalf("invalid entry accepted: %+v", e)
		}
	}
}

type sequentialAt struct{ io.ReadSeeker }

func (s sequentialAt) ReadAt(p []byte, off int64) (int, error) {
	if _, err := s.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	return io.ReadFull(s, p)
}

type zeros struct{}

func (zeros) ReadAt(p []byte, _ int64) (int, error) { clear(p); return len(p), nil }

func TestZIP64SizesAndOffsets(t *testing.T) {
	entries := []Entry{
		{Name: "huge", Size: math.MaxUint32},
		{Name: "huge2", Size: 1<<32 + 70},
		{Name: "after", Size: 1, CRC32: crc32.ChecksumIEEE([]byte{0})},
	}
	a, err := New(entries)
	if err != nil {
		t.Fatal(err)
	}
	r := a.Reader(func(id string) (io.ReadSeekCloser, error) {
		return memoryFile{io.NewSectionReader(zeros{}, 0, 1<<33)}, nil
	})
	defer r.Close()
	z, err := zip.NewReader(sequentialAt{r}, a.Size())
	if err != nil || len(z.File) != len(entries) {
		t.Fatal(err, z)
	}
	for i, f := range z.File {
		off, err := f.DataOffset()
		end := a.directory
		if i+1 < len(entries) {
			end = a.offsets[i+1].local
		}
		if err != nil || f.UncompressedSize64 != uint64(entries[i].Size) || off+int64(f.UncompressedSize64) != end {
			t.Fatal(f.Name, off, f.UncompressedSize64, err)
		}
	}
	last, err := z.File[2].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer last.Close()
	if n, err := io.Copy(io.Discard, last); n != 1 || err != nil {
		t.Fatal(n, err)
	}
}

func TestHundredThousandEntries(t *testing.T) {
	entries := make([]Entry, 100000)
	for i := range entries {
		entries[i].Name = fmt.Sprintf("图集/%06d.bin", i)
	}
	start := time.Now()
	a, err := New(entries)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("layout for %d entries: %s", len(entries), time.Since(start))
	r := a.Reader(func(id string) (io.ReadSeekCloser, error) {
		t.Fatal("reading the directory opened a file")
		return nil, fs.ErrInvalid
	})
	defer r.Close()
	z, err := zip.NewReader(sequentialAt{r}, a.Size())
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != len(entries) || z.File[len(entries)-1].Name != entries[len(entries)-1].Name {
		t.Fatalf("wrong ZIP64 directory: %d files", len(z.File))
	}
}
