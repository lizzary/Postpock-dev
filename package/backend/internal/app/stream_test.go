package app

import (
	"fmt"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postpock/internal/host"
	"postpock/internal/search"
)

type slowDownload struct {
	*httptest.ResponseRecorder
	started, resume chan struct{}
}

func (w *slowDownload) Write(data []byte) (int, error) {
	if w.started != nil {
		close(w.started)
		w.started = nil
		<-w.resume
	}
	return w.ResponseRecorder.Write(data)
}

func TestDownloadWhileDeletingAuthor(t *testing.T) {
	c := client(t)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"Reader"}`, 200), "id")
	data := strings.Repeat("download", 1<<16)
	id := c.upload(t, "document.bin", data, "attachment")
	post := decodePost(t, c.saved(t, "POST authors/"+author+"/posts", `{"title":"File","body":[{"type":"file","fileId":"`+id+`"}]}`))
	path := "/api/files/" + post.Files[0].ID + "/download"
	started, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	w := &slowDownload{httptest.NewRecorder(), started, resume}
	go func() { defer close(done); c.ServeHTTP(w, httptest.NewRequest("GET", testOrigin+path, nil)) }()
	defer func() {
		close(resume)
		<-done
		if w.Code != 200 || w.Body.String() != data {
			t.Errorf("download lost after deletion: %d, %d bytes", w.Code, w.Body.Len())
		}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	c.call(t, "DELETE authors/"+author, "", 200)
	c.dbs.active.library.Wait()
	c.fetch(t, path, "", 404)
}

func videoFixture(t *testing.T, source string) (*libraryClient, []byte) {
	t.Helper()
	program := testProgramDir(t)
	ffmpeg := filepath.Join(program, "dependence", "ffmpeg", "ffmpeg.exe")
	c := client(t)
	c.dbs.programDir = program
	if err := c.dbs.Switch(t.Context(), filepath.Join(c.ProgramDir, "video")); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-nostdin", "-f", "lavfi", "-i", source, "-threads", "1", fixture)
	host.HideWindow(cmd)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %.250s", err, output)
	}
	clip, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return c, clip
}

func TestVideoAndAttachments(t *testing.T) {
	c, clip := videoFixture(t, "color=c=red:size=320x180:d=2")
	author := field(t, c.call(t, "POST authors", `{"name":"Video","platformId":"x"}`, 200), "id")
	good := c.upload(t, "movie.unknown", string(clip), "video")
	broken := c.upload(t, "broken.mp4", string(clip[:64]), "video")
	doc := c.upload(t, "broken.docx", "corrupt", "attachment")
	img := c.upload(t, "card.png", uploadPNG(t), "image")
	cover := c.upload(t, "cover.png", uploadPNG(t), "image")
	raw := c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"Test","coverId":%q,"body":[{"type":"video","fileId":%q},{"type":"video","fileId":%q},{"type":"file","fileId":%q},{"type":"linkCard","link":{"url":"https://example.com"},"fileId":%q}]}`, cover, good, broken, doc, img), `"textReason":"damaged"`)
	p := decodePost(t, raw)
	if len(p.Files) != 5 || p.Files[0].DurationMS != 2000 || p.Files[0].Width != 320 || p.Files[3].Role != "linkImage" || p.CoverID == nil || p.Files[4].ID != *p.CoverID {
		t.Fatal(raw)
	}
	c.call(t, "GET authors/"+author, "", 200, `"fileCount":4`)
	path := "/media/" + p.Files[0].ID
	for _, start := range []int{len(clip) / 2, 0, len(clip) - 21} {
		w := c.fetch(t, path, fmt.Sprintf("bytes=%d-", start), 206)
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "media-src 'self'") {
			t.Fatal("native player cannot load its own media source")
		}
		if w.Header().Get("Content-Type") != "video/mp4" || w.Body.String() != string(clip[start:]) {
			t.Fatal(w.Header())
		}
	}
	if w := c.fetch(t, path+"/small", "", 200); w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal(w.Header())
	}
	if w := c.fetch(t, "/media/"+p.Files[1].ID+"/medium", "", 404); !strings.Contains(w.Body.String(), "noPreview") {
		t.Fatal(w.Body)
	}
	c.fetch(t, "/api/files/"+p.Files[1].ID+"/download", "", 200)

	// Clearing the explicit cover should skip the damaged clip and the link card.
	raw = c.call(t, "PATCH posts/"+p.ID, fmt.Sprintf(`{"revision":1,"coverId":"","body":[{"type":"video","fileId":%q},{"type":"file","fileId":%q},{"type":"video","fileId":%q},{"type":"linkCard","link":{"url":"https://example.com"},"fileId":%q}]}`,
		p.Files[1].ID, p.Files[2].ID, p.Files[0].ID, p.Files[3].ID), 200)
	updated := decodePost(t, raw)
	if updated.ExplicitCoverID != nil || updated.CoverID == nil || *updated.CoverID != p.Files[0].ID || len(updated.Files) != 4 {
		t.Fatal(raw)
	}
	c.call(t, "GET posts/covers", "", 200, `"coverId":"`+*updated.CoverID+`"`)
	c.call(t, "GET index/posts?parts=true", "", 200, `"coverId":"`+*updated.CoverID+`"`)
	hits := c.words(t, search.WordQuery{Text: p.Title})
	if len(hits.Posts) != 1 || hits.Posts[0].CoverID == nil || *hits.Posts[0].CoverID != *updated.CoverID {
		t.Fatal(hits)
	}
	w := c.fetch(t, "/media/"+*updated.CoverID+"/medium", "", 200)
	frame, err := jpeg.Decode(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := frame.At(160, 90).RGBA(); r < 0xe000 || g > 0x1000 || b > 0x1000 {
		t.Fatalf("expected a frame from the red video, got %d %d %d", r, g, b)
	}
}
