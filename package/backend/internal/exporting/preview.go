package exporting

import (
	"context"
	"strings"
	"time"

	"postpock/internal/library"
)

type Tree struct {
	Time        time.Time `json:"time"`
	Posts       int       `json:"posts"` // Markdown documents among the files. Zero when exporting files.
	Files       int       `json:"files"`
	Bytes       int64     `json:"bytes"`
	Directories int       `json:"directories"`
	Root        *Folder   `json:"root"`
}

type Folder struct {
	Name        string        `json:"name"`
	Count       int           `json:"count"`
	Bytes       int64         `json:"bytes"`
	Directories []*Folder     `json:"directories"`
	Files       []PreviewFile `json:"files"`
	Remaining   int           `json:"remaining"`
	children    map[string]*Folder
}

type PreviewFile struct {
	FileID string `json:"fileId,omitempty"`
	PostID string `json:"postId,omitempty"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
}

func folder(name string) *Folder {
	return &Folder{Name: name, Directories: []*Folder{}, Files: []PreviewFile{}, children: make(map[string]*Folder)}
}

func Preview(ctx context.Context, lib *library.Service, req Request, lang string, now time.Time) (Tree, error) {
	return single(lib).Preview(ctx, req, lang, now)
}

func (c Collection) Preview(ctx context.Context, req Request, lang string, now time.Time) (Tree, error) {
	req.preview = true
	sel, err := c.selectAuthors(ctx, req)
	if err != nil {
		return Tree{}, err
	}
	entries, _, err := sel.plan(ctx, lang, now)
	if err != nil {
		return Tree{}, err
	}
	tree := Tree{Time: req.timestamp(now), Root: folder("")}
	if req.Limit == 0 {
		req.Limit = 5
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return Tree{}, err
		}
		d := tree.Root
		path := e.Name
		for {
			if !e.IsDir() {
				d.Count++
				d.Bytes += e.Size
			}
			name, rest, dir := strings.Cut(path, "/")
			if !dir {
				break
			}
			if d.children[name] == nil {
				tree.Directories++
				child := folder(name)
				d.children[name] = child
				d.Directories = append(d.Directories, child)
			}
			d, path = d.children[name], rest
		}
		if e.IsDir() {
			continue
		}
		f := PreviewFile{Name: path, Size: e.Size, FileID: e.FileID}
		if ResolveMode(req.Mode) == ModePosts && !strings.HasPrefix(e.Name, assetDir+"/") {
			f.PostID, f.FileID = e.FileID, ""
			tree.Posts++
		}
		if len(d.Files) < req.Limit {
			d.Files = append(d.Files, f)
		} else {
			d.Remaining++
		}
	}
	tree.Files, tree.Bytes = tree.Root.Count, tree.Root.Bytes
	return tree, nil
}
