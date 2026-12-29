package doctext

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"
)

func TestMain(m *testing.M) {
	if IsWorker() {
		if os.Getenv("POSTPOCK_TEST_KILL_WORKER") != "" {
			io.WriteString(os.Stdout, "unfinished")
			self, _ := os.FindProcess(os.Getpid())
			self.Kill()
			os.Exit(1)
		}
		os.Exit(RunWorker())
	}
	os.Exit(m.Run())
}

func sample(t *testing.T, name string, data []byte) *os.File {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := root.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	return file
}

func TestTextAndHTML(t *testing.T) {
	const phrase = "明日も会いましょう。"
	for _, name := range []string{"文章.TXT", "文章.html", "a.htm"} {
		content := phrase
		if filepath.Ext(name) != ".TXT" {
			content = "<html><head><meta charset=shift_jis></head><body><p>" + phrase + "</p></body></html>"
		}
		file := sample(t, name, encoded(t, japanese.ShiftJIS, content))
		if _, err := file.Seek(2, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		text, reason := Extract(t.Context(), file, name)
		if strings.TrimSpace(text) != phrase || reason != "" {
			t.Errorf("%s: got %q, %q", name, text, reason)
		}
		if pos, err := file.Seek(0, io.SeekCurrent); err != nil || pos != 2 {
			t.Errorf("offset after worker: %d (%v)", pos, err)
		}
	}
}

func TestPDFs(t *testing.T) {
	// The fixtures are one-page PDFs generated with ReportLab, plus a blank
	// pypdf page protected with the test password "example".
	for _, tc := range []struct{ name, text, reason string }{
		{"password.pdf", "", "encrypted"},
		{"text.pdf", "PostPock", ""},
		{"no-text.pdf", "", ""},
	} {
		file, err := os.Open(filepath.Join("..", "..", "testdata", "doctext", tc.name))
		if err != nil {
			t.Fatal(err)
		}
		text, reason := Extract(t.Context(), file, tc.name)
		file.Close()
		if strings.TrimSpace(text) != tc.text || reason != tc.reason {
			t.Errorf("%s: got %q, %q", tc.name, text, reason)
		}
	}
}

func archive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, value := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArchiveTypes(t *testing.T) {
	for name, entries := range map[string]map[string]string{
		"投稿.docx": {
			"[Content_Types].xml": "<Types/>",
			"word/document.xml":   "<w:document xmlns:w='http://schemas.openxmlformats.org/wordprocessingml/2006/main'><w:body><w:p><w:r><w:t>中日文テスト</w:t></w:r></w:p></w:body></w:document>",
		},
		"book.xlsx": {
			"[Content_Types].xml":      "<Types/>",
			"xl/workbook.xml":          "<workbook><sheets><sheet name='News' sheetId='1'/></sheets></workbook>",
			"xl/worksheets/sheet1.xml": "<worksheet><sheetData><row r='1'><c r='A1' t='str'><v>中日文テスト</v></c></row></sheetData></worksheet>",
		},
		"slides.pptx": {
			"[Content_Types].xml":   "<Types/>",
			"ppt/presentation.xml":  "<presentation/>",
			"ppt/slides/slide1.xml": "<sld><cSld><spTree><sp><txBody><p><r><t>中日文テスト</t></r></p></txBody></sp></spTree></cSld></sld>",
		},
		"open.odt": {
			"mimetype":    "application/vnd.oasis.opendocument.text",
			"content.xml": "<office:document-content xmlns:office='urn:oasis:names:tc:opendocument:xmlns:office:1.0' xmlns:text='urn:oasis:names:tc:opendocument:xmlns:text:1.0'><office:body><office:text><text:p>中日文テスト</text:p></office:text></office:body></office:document-content>",
		},
		"book.epub": {
			"mimetype":               "application/epub+zip",
			"META-INF/container.xml": "<container><rootfiles><rootfile full-path='content.opf' media-type='application/oebps-package+xml'/></rootfiles></container>",
			"content.opf":            "<package><manifest><item id='chapter' href='first.xhtml' media-type='application/xhtml+xml'/></manifest><spine><itemref idref='chapter'/></spine></package>",
			"first.xhtml":            "<html><body><p>中日文テスト</p></body></html>",
		},
	} {
		file := sample(t, name, archive(t, entries))
		text, reason := Extract(t.Context(), file, name)
		if !strings.Contains(text, "中日文テスト") || reason != "" {
			t.Errorf("%s: got %q, %q", name, text, reason)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file.Name(), file.Name()+".saved"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExtractionFailures(t *testing.T) {
	// Some programs write the allocation table of the whole file first.
	container := append([]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"), make([]byte, 1<<20)...)
	protected := slices.Concat(container, []byte(strings.Join(strings.Split("EncryptedPackage", ""), "\x00")+"\x00"))
	for _, tc := range []struct {
		name, reason string
		data         []byte
	}{
		{"unsupported.zip", "", nil},
		{"broken.docx", "damaged", []byte("not a zip file")},
		{"broken.pdf", "damaged", []byte("not a PDF")},
		{"renamed.docx", "damaged", container},
		{"protected.docx", "encrypted", protected},
		{"protected.odt", "encrypted", archive(t, map[string]string{"META-INF/manifest.xml": "<manifest:encryption-data/>"})},
		{"long.txt", "tooLarge", bytes.Repeat([]byte("文"), maxRunes+1)},
	} {
		text, reason := Extract(t.Context(), sample(t, tc.name, tc.data), tc.name)
		if text != "" || reason != tc.reason {
			t.Errorf("%s: got %d bytes, %q", tc.name, len(text), reason)
		}
	}
	file, err := os.CreateTemp(t.TempDir(), "*.pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := file.Truncate(maxBytes + 1); err != nil {
		t.Fatal(err)
	}
	if _, reason := Extract(t.Context(), file, "large.pdf"); reason != "tooLarge" {
		t.Fatalf("input size: %q", reason)
	}
}

func TestWorkerTermination(t *testing.T) {
	file := sample(t, "test.txt", []byte("complete"))
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, reason := Extract(expired, file, "test.txt"); reason != "tooLarge" {
		t.Fatalf("deadline: %q", reason)
	}
	t.Run("killed during output", func(t *testing.T) {
		t.Setenv("POSTPOCK_TEST_KILL_WORKER", "1")
		if text, reason := Extract(t.Context(), file, "test.txt"); text != "" || reason != "damaged" {
			t.Fatalf("got %q, %q", text, reason)
		}
	})
	if text, reason := Extract(t.Context(), file, "test.txt"); text != "complete" || reason != "" {
		t.Fatalf("got %q, %q", text, reason)
	}
}
