package snapshots

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"strings"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/oklog/ulid/v2"

	"postpock/internal/library"
)

// One independent pack per distinct database keeps a selective export
// self-contained. Its index covers just one blob at offset 12 (PACK header).
type databasePack struct {
	blob, sum plumbing.Hash
	crc       uint32
}

func (p databasePack) base() string { return "objects/pack/pack-" + p.sum.String() }

func (p databasePack) index() ([]byte, error) {
	var w idxfile.Writer
	w.Add(p.blob, 12, p.crc)
	if err := w.OnFooter(p.sum); err != nil {
		return nil, err
	}
	idx, err := w.Index()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	_, err = idxfile.NewEncoder(&buf).Encode(idx)
	return buf.Bytes(), err
}

// Hash the Git blob, compressed entry and pack while streaming the file once.
// go-git's general-purpose pack indexer inflates whole objects to resolve
// deltas. Here the database is the sole entry and never needs buffering.
func encodeDatabase(ctx context.Context, dst io.Writer, src io.Reader, size int64) (databasePack, error) {
	var p databasePack
	checksum := sha1.New()
	out := io.MultiWriter(dst, checksum)
	if _, err := io.WriteString(out, "PACK\x00\x00\x00\x02\x00\x00\x00\x01"); err != nil {
		return p, err
	}
	crc := crc32.NewIEEE()
	entry := io.MultiWriter(out, crc)
	// The first byte holds type and four size bits, followed by 7-bit groups.
	header := []byte{byte(plumbing.BlobObject)<<4 | byte(size&15)}
	if size >= 16 {
		header[0] |= 0x80
		header = binary.AppendUvarint(header, uint64(size)>>4)
	}
	if _, err := entry.Write(header); err != nil {
		return p, err
	}
	hash := plumbing.NewHasher(plumbing.BlobObject, size)
	z := zlib.NewWriter(entry)
	n, err := io.Copy(io.MultiWriter(z, hash), archiveReader{ctx, src})
	if err = errors.Join(err, z.Close()); err != nil {
		return p, err
	}
	if n != size {
		return p, errors.New("snapshot.db changed size during packing")
	}
	p = databasePack{blob: hash.Sum(), sum: plumbing.Hash(checksum.Sum(nil)), crc: crc.Sum32()}
	_, err = dst.Write(p.sum[:])
	return p, err
}

func writeDatabase(ctx context.Context, repo *git.Repository, filename string) (plumbing.Hash, error) {
	storage, ok := repo.Storer.(*filesystem.Storage)
	if !ok {
		return plumbing.ZeroHash, errors.New("snapshot pack requires filesystem storage")
	}
	root, err := os.OpenRoot(storage.Filesystem().Root())
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer root.Close()
	src, err := os.Open(filename)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if err := root.MkdirAll("objects/pack", 0700); err != nil {
		return plumbing.ZeroHash, err
	}
	tmp := "objects/pack/tmp_" + ulid.Make().String()
	dst, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer root.Remove(tmp)
	p, err := encodeDatabase(ctx, dst, src, info.Size())
	if err == nil {
		err = dst.Sync()
	}
	if err = errors.Join(err, dst.Close()); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := ctx.Err(); err != nil {
		return plumbing.ZeroHash, err
	}
	packs, err := databasePacks(ctx, root.FS())
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if existing, ok := packs[p.blob]; ok {
		if err := existing.copy(ctx, root.FS(), io.Discard); err != nil {
			return plumbing.ZeroHash, fmt.Errorf("reuse snapshot.db %s: %w", p.blob, err)
		}
		return p.blob, nil
	}
	if err := p.install(root, tmp, ""); err != nil {
		return plumbing.ZeroHash, err
	}
	storage.Reindex()
	return p.blob, nil
}

// Publish the index first. Readers enumerate .pack files and therefore
// cannot discover a new pack before its complete index is available.
func (p databasePack) install(root *os.Root, tmp, prefix string) error {
	idx, err := p.index()
	if err != nil {
		return err
	}
	f, err := root.OpenFile(tmp+".idx", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp + ".idx")
	if _, err = f.Write(idx); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := root.Rename(tmp+".idx", prefix+p.base()+".idx"); err != nil {
		return err
	}
	return root.Rename(tmp, prefix+p.base()+".pack")
}

// Only accept the exact v2 index for a single, non-delta blob. Regenerating
// it avoids allocations based on an untrusted fanout table inside a ZIP.
func readPackIndex(src fs.FS, name string) (databasePack, error) {
	var p databasePack
	f, err := src.Open(name)
	if err != nil {
		return p, err
	}
	defer f.Close()
	const names = 8 + 256*4 // signature, version and fanout
	const length = names + sha1.Size + 4 + 4 + 2*sha1.Size
	data, err := io.ReadAll(io.LimitReader(f, length+1))
	if err != nil {
		return p, err
	}
	if len(data) != length {
		return p, errInvalidArchive
	}
	p.blob = plumbing.Hash(data[names:])
	p.crc = binary.BigEndian.Uint32(data[names+sha1.Size:])
	p.sum = plumbing.Hash(data[length-2*sha1.Size:])
	idx, err := p.index()
	if err != nil {
		return p, err
	}
	if name != p.base()+".idx" || p.blob.IsZero() || !bytes.Equal(idx, data) {
		return p, errInvalidArchive
	}
	return p, nil
}

func databasePacks(ctx context.Context, src fs.FS) (map[plumbing.Hash]databasePack, error) {
	files, err := fs.ReadDir(src, "objects/pack")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	packs := make(map[plumbing.Hash]databasePack)
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := "objects/pack/" + file.Name()
		if !strings.HasSuffix(name, ".pack") {
			continue
		}
		p, err := readPackIndex(src, strings.TrimSuffix(name, ".pack")+".idx")
		if err != nil {
			return nil, fmt.Errorf("read index for %s: %w", name, err)
		}
		if _, exists := packs[p.blob]; exists {
			return nil, errInvalidArchive
		}
		packs[p.blob] = p
	}
	return packs, nil
}

// Transfer a single verified pack verbatim. Check both the Git envelope and
// the uncompressed database, including when the destination already has it.
func (p databasePack) copy(ctx context.Context, src fs.FS, dst io.Writer) error {
	return p.stream(ctx, src, dst, io.Discard)
}

// Materialize only verified bytes in the library's temporary directory.
// ReadSnapshot may replace this working file during migration. The Git
// blob, its commit hash and any exported copies stay immutable.
func (p databasePack) extract(ctx context.Context, src fs.FS, dir string) (string, error) {
	tmp, err := os.CreateTemp(dir, "snapshot_*.db")
	if err != nil {
		return "", err
	}
	err = p.stream(ctx, src, io.Discard, tmp)
	if err = errors.Join(err, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return "", fmt.Errorf("read snapshot.db: %w", err)
	}
	return tmp.Name(), nil
}

func (p databasePack) checkVersion(ctx context.Context, src fs.FS, dir string) error {
	filename, err := p.extract(ctx, src, dir)
	if err != nil {
		return err
	}
	defer os.Remove(filename)
	return library.CheckSnapshotVersion(ctx, filename)
}

func (p databasePack) stream(ctx context.Context, src fs.FS, packed, unpacked io.Writer) error {
	f, err := src.Open(p.base() + ".pack")
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	scan := packfile.NewScanner(io.TeeReader(archiveReader{ctx, f}, packed))
	if _, count, err := scan.Header(); err != nil || count != 1 {
		return errors.Join(fmt.Errorf("%w: expected one snapshot.db object", errInvalidArchive), err)
	}
	header, err := scan.NextObjectHeader()
	if err != nil || header.Type != plumbing.BlobObject || header.Length < 0 {
		return errors.Join(fmt.Errorf("%w: invalid snapshot.db blob header", errInvalidArchive), err)
	}
	hash := plumbing.NewHasher(plumbing.BlobObject, header.Length)
	n, crc, err := scan.NextObject(io.MultiWriter(hash, unpacked))
	if err != nil || n != header.Length || crc != p.crc || hash.Sum() != p.blob {
		return errors.Join(fmt.Errorf("%w: snapshot.db checksum mismatch", errInvalidArchive), err)
	}
	sum, err := scan.Checksum()
	if err != nil || sum != p.sum {
		return errors.Join(fmt.Errorf("%w: snapshot.db pack checksum mismatch", errInvalidArchive), err)
	}
	// SeekFromStart returns the consumed byte count even for a non-seekable
	// source. Check it before draining to force ZIP checksum verification.
	used, _ := scan.SeekFromStart(0)
	if used != info.Size() {
		return fmt.Errorf("%w: unexpected data after snapshot.db pack", errInvalidArchive)
	}
	return scan.Close()
}
