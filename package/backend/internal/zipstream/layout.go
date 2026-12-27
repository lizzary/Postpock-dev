// Package zipstream provides seekable, uncompressed ZIPs over immutable originals.
package zipstream

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"math"
	"strings"
	"time"
)

type Entry struct {
	Name     string
	FileID   string
	Size     int64
	CRC32    uint32
	Modified time.Time
}

// Retain only one copy of each name. Both headers can be reconstructed at
// any byte offset, even when multiple clients resume the same download.
type Archive struct {
	entries        []Entry
	offsets        []offset
	directory, end int64
	trailer        []byte
}

type offset struct {
	local, central int64
}

const (
	zip32Max         = math.MaxUint32
	localSize        = 30
	centralSize      = 46
	timestampSize    = 9
	zip64TrailerSize = 98 // 56-byte ZIP64 end record, 20-byte locator, 22-byte ZIP end record
)

// New takes ownership of entries. Offsets in the central directory are
// relative to its start. The ZIP64 extra includes only overflowing fields.
func New(entries []Entry) (*Archive, error) {
	a := &Archive{entries: entries, offsets: make([]offset, len(entries))}
	var local, central int64
	for i, e := range entries {
		if len(e.Name) > math.MaxUint16 || !fs.ValidPath(e.Name) || e.Name == "." || strings.ContainsAny(e.Name, "\x00\\:") || e.Size < 0 {
			return nil, errors.New("invalid ZIP entry")
		}
		a.offsets[i] = offset{local, central}
		width := int64(len(e.Name)) + timestampSize
		if e.Size >= zip32Max {
			width += 20 // ZIP64 extra header and both sizes
		}
		if local >= zip32Max {
			central += 8
			if e.Size < zip32Max {
				central += 4
			}
		}
		central += centralSize + width
		if e.Size > math.MaxInt64-local-central-width-localSize-zip64TrailerSize {
			return nil, errors.New("ZIP exceeds addressable size")
		}
		local += localSize + width + e.Size
	}
	a.directory, a.end = local, local+central
	a.trailer = a.footer()
	return a, nil
}

func (a *Archive) Size() int64 { return a.end + int64(len(a.trailer)) }

type record []byte

func (b *record) u16(x uint16) { *b = binary.LittleEndian.AppendUint16(*b, x) }
func (b *record) u32(x uint32) { *b = binary.LittleEndian.AppendUint32(*b, x) }
func (b *record) u64(x int64)  { *b = binary.LittleEndian.AppendUint64(*b, uint64(x)) }

func (a *Archive) header(b record, i int, central bool) record {
	e, loc := a.entries[i], a.offsets[i].local
	large, far := e.Size >= zip32Max, central && loc >= zip32Max
	var extra uint16
	if large {
		extra += 16
	}
	if far {
		extra += 8
	}
	if central {
		b.u32(0x02014b50)
		b.u16(45) // made by DOS, 4.5
	} else {
		b.u32(0x04034b50)
	}
	if extra > 0 {
		b.u16(45)
		extra += 4
	} else {
		b.u16(20)
	}
	b.u16(1 << 11) // UTF-8
	b.u16(0)       // Store, no data descriptor
	t := e.Modified
	b.u16(uint16(t.Hour()<<11 | t.Minute()<<5 | t.Second()/2))
	b.u16(uint16(min(127, max(0, t.Year()-1980))<<9 | int(t.Month())<<5 | t.Day()))
	b.u32(e.CRC32)
	size := uint32(min(e.Size, zip32Max))
	b.u32(size)
	b.u32(size)
	b.u16(uint16(len(e.Name)))
	b.u16(extra + timestampSize)
	if central {
		b.u16(0) // comment
		b.u16(0) // disk
		b.u16(0) // internal attributes
		b.u32(0) // external attributes
		b.u32(uint32(min(loc, zip32Max)))
	}
	b = append(b, e.Name...)
	if extra > 0 {
		b.u16(1)
		b.u16(extra - 4)
		if large {
			b.u64(e.Size)
			b.u64(e.Size)
		}
		if far {
			b.u64(loc)
		}
	}
	b.u16(0x5455) // Extended Timestamp, modification time only
	b.u16(5)
	b = append(b, 1)
	b.u32(uint32(min(zip32Max, max(0, t.Unix()))))
	return b
}

func (a *Archive) footer() record {
	count, length := int64(len(a.entries)), a.end-a.directory
	b := make(record, 0, zip64TrailerSize)
	if count >= math.MaxUint16 || length >= zip32Max || a.directory >= zip32Max {
		b.u32(0x06064b50) // ZIP64 end of central directory
		b.u64(44)
		b.u16(45)
		b.u16(45)
		b.u32(0)
		b.u32(0)
		b.u64(count)
		b.u64(count)
		b.u64(length)
		b.u64(a.directory)
		b.u32(0x07064b50) // ZIP64 locator
		b.u32(0)
		b.u64(a.end)
		b.u32(1)
	}
	b.u32(0x06054b50)
	b.u16(0)
	b.u16(0)
	b.u16(uint16(min(math.MaxUint16, count)))
	b.u16(uint16(min(math.MaxUint16, count)))
	b.u32(uint32(min(zip32Max, length)))
	b.u32(uint32(min(zip32Max, a.directory)))
	b.u16(0)
	return b
}
