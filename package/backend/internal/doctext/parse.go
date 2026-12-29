package doctext

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsawler/tabula"
	"github.com/tsawler/tabula/reader"
	"postpock/internal/host"
)

var (
	errEncrypted = errors.New("encrypted document")
	errTooLarge  = errors.New("document exceeds extraction limit")
)

func readDocument(file *os.File, info os.FileInfo, ext string) (string, error) {
	switch ext {
	case ".txt", ".html", ".htm":
		// Even UTF-32 cannot fit more input than this within the text limit.
		if ext == ".txt" && info.Size() > maxRunes*4+4 {
			return "", errTooLarge
		}
		data := make([]byte, info.Size())
		if _, err := io.ReadFull(file, data); err != nil {
			return "", err
		}
		data, err := decode(data, ext != ".txt")
		if err != nil || ext == ".txt" {
			return string(data), err
		}
		text, _, err := tabula.FromHTMLReader(bytes.NewReader(data)).Text()
		return text, err
	case ".pdf":
		doc, err := reader.NewReader(file)
		if err != nil {
			return "", err
		}
		text, _, err := tabula.FromReader(doc).Text()
		return text, err
	default:
		if err := checkArchive(file, info.Size()); err != nil {
			return "", err
		}
		return readArchive(file, info, ext)
	}
}

// Tabula's Office readers require a filename. Use the kernel's path for the
// inherited handle and pin the same file against removal while Tabula opens it.
func readArchive(file *os.File, info os.FileInfo, ext string) (string, error) {
	path, err := host.LocalFilePath(file)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ext) {
		return "", os.ErrInvalid
	}
	pin, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer pin.Close()
	current, err := pin.Stat()
	if err != nil || !os.SameFile(info, current) {
		return "", os.ErrInvalid
	}
	text, _, err := tabula.Open(path).Text()
	return text, err
}

func checkArchive(file *os.File, size int64) error {
	z, err := zip.NewReader(file, size)
	if err != nil {
		// Password-protected OOXML uses an OLE container instead of ZIP. Its
		// directory, which names the encrypted package, may be anywhere.
		data := make([]byte, size)
		if _, e := file.ReadAt(data, 0); e == nil &&
			bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")) &&
			bytes.Contains(data, []byte("E\x00n\x00c\x00r\x00y\x00p\x00t\x00e\x00d\x00P\x00a\x00c\x00k\x00a\x00g\x00e\x00")) {
			return errEncrypted
		}
		return err
	}
	// Bound expansion before any XML parser allocates a document tree.
	remaining := uint64(maxBytes)
	for _, f := range z.File {
		if f.Flags&1 != 0 {
			return errEncrypted
		}
		if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".xhtml") {
			continue
		}
		if f.UncompressedSize64 > remaining {
			return errTooLarge
		}
		remaining -= f.UncompressedSize64
		if f.Name == "META-INF/manifest.xml" {
			r, err := f.Open()
			if err != nil {
				return err
			}
			data, err := io.ReadAll(io.LimitReader(r, 1<<20))
			r.Close()
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte("encryption-data")) {
				return errEncrypted
			}
		}
	}
	return nil
}
