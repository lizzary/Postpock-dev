package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"postpock/internal/tasks"
)

// Opt in with a client-side output directory for checking shell and external
// unzip compatibility. Only the HTTP client writes an archive to disk.
func TestExportZIP64(t *testing.T) {
	dest := os.Getenv("POSTPOCK_TEST_ZIP64_DIR")
	if dest == "" {
		t.Skip("set POSTPOCK_TEST_ZIP64_DIR for a >4 GiB HTTP download")
	}
	c := client(t)
	const size = (1 << 32) + (8 << 20)
	author := field(t, c.call(t, "POST authors", `{"platformId":"x","name":"作者"}`, 200), "id")
	huge, err := c.dbs.active.ingest.Upload(t.Context(), "海の絵.bin", io.MultiReader(io.LimitReader(zeroStream{}, size-4), strings.NewReader("tail")))
	if err != nil {
		t.Fatal(err)
	}
	small := c.upload(t, "中文.txt", "读到末尾", "attachment")
	c.saved(t, "POST authors/"+author+"/posts", fmt.Sprintf(`{"title":"花火","body":[{"type":"file","fileId":%q},{"type":"file","fileId":%q}]}`, huge.ID, small))
	job := c.call(t, "POST exports", fmt.Sprintf(`{"mode":"files","authorIds":[%q],"template":[{"key":"name"}]}`, author), 202)
	id := field(t, job, "taskId")
	total := waitTask(t, c, id, tasks.Done).Result["bytes"]
	if total <= size {
		t.Fatal("unexpected ZIP size", total)
	}
	srv := httptest.NewServer(c)
	defer srv.Close()
	get := func(part string, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/api/exports/"+id+"/archive", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = strings.TrimPrefix(testOrigin, "http://")
		if part != "" {
			req.Header.Set("Range", part)
			req.Header.Set("If-Range", `"`+id+`"`)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != status {
			resp.Body.Close()
			t.Fatalf("GET %s: %s", part, resp.Status)
		}
		return resp
	}
	out, err := os.CreateTemp(dest, "PostPock-*.zip")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = out.Close() })
	resumed := sha256.New()
	w := io.MultiWriter(out, resumed)
	const split = (1 << 32) + 123
	start := get("", 200)
	n, err := io.CopyN(w, start.Body, split)
	start.Body.Close()
	if err != nil || n != split || start.ContentLength != total {
		t.Fatal(n, start.ContentLength, total, err)
	}
	tail := get(fmt.Sprintf("bytes=%d-", split), 206)
	n, err = io.Copy(w, tail.Body)
	tail.Body.Close()
	if err != nil || n != total-split || tail.ContentLength != n {
		t.Fatal(n, tail.ContentLength, err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	full := sha256.New()
	resp := get("", 200)
	n, err = io.Copy(full, resp.Body)
	resp.Body.Close()
	if err != nil || n != total || !bytes.Equal(full.Sum(nil), resumed.Sum(nil)) {
		t.Fatal("resumed download differs", n, err)
	}
	z, err := zip.OpenReader(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 2 || z.File[0].Name != "海の絵.bin" || z.File[0].UncompressedSize64 != size || z.File[1].Name != "中文.txt" {
		t.Fatal("wrong ZIP64 metadata")
	}
	for _, file := range z.File {
		f, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, f)
		f.Close()
		if err != nil || uint64(n) != file.UncompressedSize64 {
			t.Fatal(file.Name, n, err)
		}
	}
	t.Logf("%s: %d bytes, resume at %d and full transfer match, CRCs verified", out.Name(), total, split)
}
