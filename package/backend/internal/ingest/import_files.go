package ingest

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"postpock/internal/filestore"
	"postpock/internal/host"
	"postpock/internal/library"
	"postpock/internal/mdimport"
)

// Markdown can be larger than the structured body (escaping, JSON markers
// and their readable fallbacks). Originals are streamed separately.
const maxMarkdown = 16 << 20

// A search answers a click in the file browser. On a whole drive it stops
// early and says so, instead of keeping the user waiting.
const (
	maxFound   = 2000
	searchTime = 10 * time.Second
)

type Found struct {
	Files     []host.FileEntry `json:"files"`
	Truncated bool             `json:"truncated"`
}

// FindMarkdown lists the posts in a folder and all folders below it. The
// originals of an export are left out unless their own folder is searched:
// a Markdown file among them is an attachment. So are other libraries,
// which cannot be imported from. Links are not followed.
func FindMarkdown(ctx context.Context, path string) (Found, error) {
	found := Found{Files: []host.FileEntry{}}
	root, err := host.LocalPath(path)
	if err != nil {
		return found, err
	}
	deadline := time.Now().Add(searchTime)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == root {
				return err
			}
			return nil // Skip what this user cannot read.
		}
		if time.Now().After(deadline) {
			found.Truncated = true
			return fs.SkipAll
		}
		if d.IsDir() {
			if path != root && strings.EqualFold(d.Name(), "access") || host.IsDatabase(path) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		if len(found.Files) == maxFound {
			found.Truncated = true
			return fs.SkipAll
		}
		if info, err := d.Info(); err == nil {
			found.Files = append(found.Files, host.FileEntry{
				Place: host.Place{Name: d.Name(), Path: path}, Size: info.Size(), ModifiedAt: info.ModTime().Local()})
		}
		return nil
	})
	return found, err
}

// Never treat a PostPock database, another author's media or a staged
// submission as an external source. Check the actual opened file too.
func openImportFile(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || !filepath.IsLocal(filepath.Base(path)) {
		return nil, host.ErrPath
	}
	dir, err := host.LocalPath(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, filepath.Base(path)))
	if err != nil {
		return nil, err
	}
	if err := checkImportFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func checkImportFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return host.ErrPath
	}
	if err := host.CheckSingleLink(f); err != nil {
		return err
	}
	actual, err := host.LocalFilePath(f)
	if err != nil {
		return err
	}
	for dir := filepath.Dir(actual); ; dir = filepath.Dir(dir) {
		if host.IsDatabase(dir) {
			return os.ErrPermission
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

// Read only identities in the planning pass, even for a large collection.
// Parsing the complete document later must confirm the same identity.
func importIdentity(path string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".md") {
		return "", host.ErrPath
	}
	f, err := openImportFile(path)
	if err != nil {
		return "", err
	}
	header, err := bufio.NewReader(io.LimitReader(f, maxMarkdown+1)).ReadBytes('\n')
	if err == io.EOF {
		err = nil
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if len(header) > maxMarkdown {
		return "", library.ErrTooLarge
	}
	id, err := mdimport.Identity(header)
	if err != nil {
		return "", library.InvalidField("markdown")
	}
	return id, nil
}

func readMarkdown(path string) (mdimport.Document, error) {
	f, err := openImportFile(path)
	if err != nil {
		return mdimport.Document{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxMarkdown+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return mdimport.Document{}, err
	}
	if len(data) > maxMarkdown {
		return mdimport.Document{}, library.ErrTooLarge
	}
	doc, err := mdimport.Parse(data, filepath.Base(path))
	if err != nil {
		return mdimport.Document{}, library.InvalidField("markdown")
	}
	return doc, nil
}

func resourcePath(markdown, ref string) (string, error) {
	// Strip URL fragments before decoding so %23 remains part of a name.
	raw, _, _ := strings.Cut(ref, "#")
	raw, _, _ = strings.Cut(raw, "?")
	if strings.HasPrefix(strings.ToLower(raw), "file:") {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Host != "" && !strings.EqualFold(u.Host, "localhost") || u.Opaque != "" {
			return "", host.ErrPath
		}
		raw = strings.TrimPrefix(u.EscapedPath(), "/")
		if !filepath.IsAbs(raw) {
			return "", host.ErrPath
		}
	}
	path, err := url.PathUnescape(raw)
	if err != nil || !utf8.ValidString(path) || path == "" || strings.ContainsAny(path, "\x00\r\n") {
		return "", host.ErrPath
	}
	if filepath.IsAbs(path) {
		return path, nil
	}
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\`) || strings.Contains(path, ":") {
		return "", host.ErrPath
	}
	return filepath.Join(filepath.Dir(markdown), path), nil
}

// Each body occurrence owns its own file. Only the explicit cover can
// share a file ID with another block, including a card or video poster.
func (s *Service) importAssets(ctx context.Context, b *submission, path string, doc *mdimport.Document) error {
	checked := make(map[string]bool)
	for _, ref := range doc.LinkedPosts {
		if checked[ref] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err := resourcePath(path, ref)
		if err != nil {
			return err
		}
		if _, err := importIdentity(target); err != nil {
			return err
		}
		checked[ref] = true
	}
	cover := doc.Cover
	doc.Cover = ""
	for i := range doc.Body {
		block := &doc.Body[i]
		for _, ref := range []*string{&block.FileID, &block.PosterID} {
			if *ref == "" {
				continue
			}
			id, err := s.importAsset(ctx, b, path, *ref, doc.Names[*ref])
			if err != nil {
				return err
			}
			if *ref == cover && doc.Cover == "" {
				doc.Cover = id
			}
			*ref = id
		}
	}
	if cover != "" && doc.Cover == "" {
		id, err := s.importAsset(ctx, b, path, cover, doc.Names[cover])
		if err != nil {
			return err
		}
		doc.Cover = id
	}
	return nil
}

func (s *Service) importAsset(ctx context.Context, b *submission, markdown, ref, name string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path, err := resourcePath(markdown, ref)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = filepath.Base(path)
	}
	f, err := filestore.New(name)
	if err != nil {
		return "", err
	}
	src, err := openImportFile(path)
	if err != nil {
		return "", err
	}
	dst, err := s.root.OpenFile(b.staged(f), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		src.Close()
		return "", err
	}
	info, err := src.Stat()
	if err == nil {
		err = f.Receive(ctx, dst, src)
	}
	if err == nil && f.Size != info.Size() {
		err = io.ErrUnexpectedEOF
	}
	if err = errors.Join(err, src.Close()); err == nil {
		err = s.processor.Inspect(ctx, dst, &f)
	}
	if err := errors.Join(err, dst.Close()); err != nil {
		return "", err
	}
	b.Files = append(b.Files, f)
	return f.ID, nil
}
