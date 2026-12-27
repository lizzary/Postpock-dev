package library

import (
	"errors"
	"os"
	"path"
	"testing"
	"time"

	"postpock/internal/content"
	"postpock/internal/filestore"
)

func seedPreviews(t *testing.T, s *Service, author, post string) (filestore.File, []string) {
	t.Helper()
	f, err := filestore.New("picture.png")
	if err != nil {
		t.Fatal(err)
	}
	f.Kind, f.MIME = "image", "image/png"
	original, err := f.Path(author, post)
	if err != nil {
		t.Fatal(err)
	}
	base := "cache/thumbs/" + f.ID
	files := []string{original, base + "-small.jpg", base + "-medium.png", base + "-large.jpg"}
	for _, name := range files {
		if err := s.root.MkdirAll(path.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := s.root.WriteFile(name, []byte(f.ID), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return f, files
}

func TestMediaCleanup(t *testing.T) {
	for _, action := range []string{"author", "platform", "purge", "expired", "restore"} {
		t.Run(action, func(t *testing.T) {
			ctx := t.Context()
			s := testLibrary(t)
			a := testAuthor(t, s)
			id := newID("post")
			pic, postPaths := seedPreviews(t, s, a.ID, id)
			avatar, profilePaths := seedPreviews(t, s, a.ID, "")
			_, keep := seedPreviews(t, s, newID("author"), newID("post"))
			_, err := s.SaveAuthor(ctx, a.ID, false, AuthorInput{Avatar: &avatar.ID}, map[string]filestore.File{"avatar": avatar})
			if err != nil {
				t.Fatal(err)
			}
			in := NewPost{Title: "With previews", Body: content.Body{{Type: "image", FileID: pic.ID}}}
			edit, err := s.PreparePost(ctx, id, a.ID, in.Patch(), []filestore.File{pic})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.SavePost(ctx, edit, ""); err != nil {
				t.Fatal(err)
			}
			undo, err := s.DeletePosts(ctx, []string{id})
			if err != nil {
				t.Fatal(err)
			}
			switch action {
			case "author":
				err = s.Delete(ctx, "author", a.ID)
			case "platform":
				err = s.Delete(ctx, "platform", a.PlatformID)
			case "purge":
				s.now = func() time.Time { return undo.ExpiresAt }
				err = s.PurgeExpired(ctx)
			case "expired":
				s.now = func() time.Time { return undo.ExpiresAt }
				if _, restoreErr := s.RestorePosts(ctx, undo.Token); !errors.Is(restoreErr, ErrConflict) {
					t.Fatalf("expired undo: %v", restoreErr)
				}
			case "restore":
				_, err = s.RestorePosts(ctx, undo.Token)
			}
			if err != nil {
				t.Fatal(err)
			}
			s.Wait()
			check := func(files []string, deleted bool) {
				t.Helper()
				for _, name := range files {
					_, err := s.root.Stat(name)
					if deleted && !errors.Is(err, os.ErrNotExist) || !deleted && err != nil {
						t.Errorf("deleted=%t %q: %v", deleted, name, err)
					}
				}
			}
			check(postPaths, action != "restore")
			check(profilePaths, action == "author" || action == "platform")
			check(keep, false)
		})
	}
}
