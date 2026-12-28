package library

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"postpock/internal/filestore"
)

func validSnapshotID(id, kind string) bool {
	raw, ok := strings.CutPrefix(id, kind+"_")
	if !ok {
		return false
	}
	u, err := ulid.ParseStrict(raw)
	return err == nil && u.String() == raw
}

// ValidateSnapshot runs before the load marker is committed. In particular,
// check uniqueness and foreign keys now so malformed imports cannot cause an
// endless retry of a database constraint failure at startup.
func ValidateSnapshot(records []SnapshotRecord) error {
	var c savedCatalog
	authors := map[string]bool{}
	ids := map[string]bool{}
	for _, r := range records {
		if ids[r.ID] {
			return invalid("duplicateId")
		}
		ids[r.ID] = true
		switch r.Kind {
		case "library":
			if err := json.Unmarshal(r.Data, &c); err != nil {
				return err
			}
		case "author", "post":
			if !validSnapshotID(r.ID, r.Kind) || r.Revision < 1 {
				return invalid("id")
			}
			if r.Kind == "author" {
				authors[r.ID] = true
			}
		default:
			return invalid("kind")
		}
		for _, f := range r.Files {
			if ids[f.ID] || !f.Valid() || f.Width < 0 || f.Height < 0 || f.DurationMS < 0 || strings.ContainsAny(f.MIME, "\r\n") {
				return invalid("file")
			}
			switch f.Kind {
			case "image", "video", "audio", "attachment":
			default:
				return invalid("fileKind")
			}
			if _, err := hex.DecodeString(f.SampleHash); len(f.SampleHash) != 32 || err != nil || f.SampleHash != strings.ToLower(f.SampleHash) {
				return invalid("sampleHash")
			}
			if _, err := filestore.New(f.Filename()); err != nil {
				return err
			}
			ids[f.ID] = true
		}
	}
	platforms := map[string]bool{}
	if c.Kind != "library" || len(c.Order) != len(authors) || !validList(c.Order, authors) {
		return invalid("authorOrder")
	}
	builtins := []string{"fanbox", "x", "fantia", "patreon"}
	for i, p := range c.Platforms {
		if platforms[p.ID] || p.Position != i || p.Revision < 1 || p.Builtin != slices.Contains(builtins, p.ID) || !p.Builtin && !validSnapshotID(p.ID, "platform") {
			return invalid("platform")
		}
		platforms[p.ID] = true
		info := Platform{Name: p.Name, Color: p.Color, Icon: optionalText(p.Icon), URL: optionalText(p.URL), AuthorURL: optionalText(p.AuthorURL)}
		if err := info.apply(PlatformInput{}); err != nil {
			return err
		}
	}
	for _, id := range builtins {
		if !platforms[id] {
			return invalid("platform")
		}
	}
	if err := c.Views.validate("", platforms, authors); err != nil {
		return err
	}

	seen := map[[2]string]bool{}
	for _, r := range records {
		var remoteID *string
		var parent string
		switch r.Kind {
		case "author":
			var a savedAuthor
			if err := json.Unmarshal(r.Data, &a); err != nil {
				return err
			}
			if !platforms[a.PlatformID] {
				return invalid("platformId")
			}
			if err := a.validate(); err != nil {
				return err
			}
			if err := a.Views.validate(a.ID, platforms, authors); err != nil {
				return err
			}
			parent, remoteID = a.PlatformID, a.RemoteID
		case "post":
			var p savedPost
			if err := json.Unmarshal(r.Data, &p); err != nil {
				return err
			}
			if !authors[p.AuthorID] || len(p.Article.Posts) != 1 {
				return invalid("post")
			}
			if err := p.validate(r.Files); err != nil {
				return err
			}
			parent, remoteID = p.AuthorID, p.Article.Posts[0].RemoteID
		}
		if remoteID != nil {
			key := [2]string{parent, *remoteID}
			if seen[key] || *remoteID == "" {
				return invalid("remoteId")
			}
			seen[key] = true
		}
	}
	return nil
}

func validList(ids []string, allowed map[string]bool) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if !allowed[id] || seen[id] {
			return false
		}
		seen[id] = true
	}
	return ids != nil
}

func (v savedViews) validate(owner string, platforms, authors map[string]bool) error {
	for scope, raw := range v {
		if owner != "" {
			if scope != "author:"+owner && scope != "export:author:"+owner && scope != "media:author:"+owner {
				return invalid("scope")
			}
		} else if scope != "home" && scope != "media" && scope != "favorites" && scope != "export:home" {
			if id, ok := strings.CutPrefix(scope, "media:platform:"); !ok || !platforms[id] {
				return invalid("scope")
			}
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return invalid("view")
		}
		for _, key := range authorLists {
			if val, ok := fields[key]; ok {
				var ids []string
				if json.Unmarshal(val, &ids) != nil || !validList(ids, authors) {
					return invalid(key)
				}
			}
		}
	}
	return nil
}

func (a savedAuthor) validate() error {
	input := AuthorInput{Name: &a.Name, PlatformID: &a.PlatformID, Crop: &a.Crop, Avatar: &a.Avatar, Header: &a.Header, Cover: &a.Cover, URL: &a.URL}
	if err := input.validate(); err != nil {
		return err
	}
	pictures := input.Pictures()
	for _, f := range a.Files {
		ref := pictures[f.Role]
		if ref == nil || *ref != f.ID || f.Kind != "image" {
			return invalid("profile")
		}
		delete(pictures, f.Role)
	}
	for _, ref := range pictures {
		if strings.HasPrefix(*ref, "file_") || strings.HasPrefix(*ref, "upload_") {
			return invalid("profile")
		}
	}
	return nil
}

func (p savedPost) validate(files []filestore.File) error {
	f := p.Article.Posts[0]
	if strings.TrimSpace(f.Title) == "" || f.TextRevision < 1 || f.Body == nil || f.SourceURL != nil && !website(*f.SourceURL) {
		return invalid("post")
	}
	for _, ms := range []int64{f.Published, f.Archived} {
		if y := time.UnixMilli(ms).Year(); y < 1 || y > 9999 {
			return invalid("date")
		}
	}
	edit := Edit{bodyFiles: map[string]bool{}}
	edit.post.Body = f.Body
	if f.Cover != nil {
		edit.post.explicitCover = *f.Cover
	}
	for _, file := range files {
		edit.bodyFiles[file.ID] = true
	}
	if _, err := f.Body.Encode(edit.bodyFiles); err != nil {
		return err
	}
	if err := edit.arrange(files); err != nil {
		return err
	}
	byID := map[string]filestore.File{}
	eligible := map[string]bool{}
	for i, file := range edit.post.Files {
		saved := p.Article.Files[i]
		if saved.ID != file.ID || saved.Role != file.Role || saved.Position != file.Position || value(saved.ImagePosition) != value(file.ImagePosition) || file.Alt != saved.Alt {
			return invalid("files")
		}
		byID[file.ID] = file.File
		eligible[file.ID] = favoriteFile(file.Role)
	}
	seen := map[string]bool{}
	for _, fav := range p.Article.Favorites {
		if seen[fav.ID] || fav.BatchOrder < 0 || fav.Position != nil && *fav.Position < 0 ||
			fav.AddedAt <= 0 || time.UnixMilli(fav.AddedAt).Year() > 9999 {
			return invalid("favorites")
		}
		if fav.FileID == nil {
			if fav.ID != f.ID {
				return invalid("favorites")
			}
		} else if *fav.FileID != fav.ID || !eligible[fav.ID] {
			return invalid("favorites")
		}
		seen[fav.ID] = true
	}
	keys := map[string]bool{}
	for _, key := range p.Article.Keys {
		if key.Key == "" || keys[key.Key] || key.Kind != "aggregate" && key.Kind != "data" {
			return invalid("keys")
		}
		keys[key.Key] = true
	}
	notes := map[string][]Note{}
	for _, note := range p.Article.Notes {
		if byID[note.FileID].ID == "" || note.Position != len(notes[note.FileID])+1 {
			return invalid("notes")
		}
		notes[note.FileID] = append(notes[note.FileID], note.Data)
	}
	for id, list := range notes {
		file := byID[id]
		if _, err := cleanNotes(list, file.Kind, file.DurationMS); err != nil {
			return err
		}
	}
	return nil
}
