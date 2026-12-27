// Package doctext isolates each untrusted document in a short-lived process.
package doctext

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsawler/tabula/core"
	"github.com/tsawler/tabula/epubdoc"
	"postpock/internal/host"
)

const (
	maxBytes      = 200 << 20
	maxRunes      = 5_000_000
	workerFlag    = "--extract-document"
	exitEncrypted = 10
	exitTooLarge  = 11
	exitDamaged   = 12
)

func Supported(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".html", ".htm", ".pdf", ".docx", ".xlsx", ".pptx", ".odt", ".epub":
		return true
	}
	return false
}

// Extract returns an empty reason on success, including PDFs without a text layer.
// The caller retains the file and must not use it concurrently.
func Extract(ctx context.Context, file *os.File, name string) (text, reason string) {
	if !Supported(name) {
		return "", ""
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", "damaged"
	}
	if info.Size() > maxBytes {
		return "", "tooLarge"
	}

	exe, err := os.Executable()
	if err != nil {
		return "", "damaged"
	}
	// The child receives the open handle, not an untrusted upload path. A
	// duplicated Windows handle shares its file position with the parent.
	offset, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", "damaged"
	}
	defer file.Seek(offset, io.SeekStart)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, workerFlag, strings.ToLower(filepath.Ext(name)))
	host.HideWindow(cmd)
	cmd.Stdin = file
	out, err := cmd.Output()
	if err == nil {
		return string(out), ""
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || cmd.ProcessState.ExitCode() == exitTooLarge {
		return "", "tooLarge"
	}
	if failed, ok := err.(*exec.ExitError); ok && strings.Contains(string(failed.Stderr), "out of memory") {
		return "", "tooLarge"
	}
	if cmd.ProcessState.ExitCode() == exitEncrypted {
		return "", "encrypted"
	}
	return "", "damaged"
}

func IsWorker() bool { return len(os.Args) == 3 && os.Args[1] == workerFlag }

// RunWorker writes only the decoded text. A crashed or killed worker can
// never produce a successful partial result.
func RunWorker() int {
	ext := os.Args[2]
	if !Supported(ext) || filepath.Ext(ext) != ext {
		return exitDamaged
	}
	info, err := os.Stdin.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return exitDamaged
	}
	if info.Size() > maxBytes {
		return exitTooLarge
	}
	if _, err := os.Stdin.Seek(0, io.SeekStart); err != nil {
		return exitDamaged
	}
	// An enclosing Windows job may forbid nesting. In that case retain a
	// Go memory target in addition to the input, expansion and time limits.
	if err := host.LimitWorkerMemory(1 << 30); err != nil {
		debug.SetMemoryLimit(512 << 20)
	}
	text, err := readDocument(os.Stdin, info, ext)
	switch {
	case errors.Is(err, core.ErrEncryptedNeedsPassword), errors.Is(err, epubdoc.ErrDRMProtected), errors.Is(err, errEncrypted):
		return exitEncrypted
	case errors.Is(err, errTooLarge), utf8.RuneCountInString(text) > maxRunes:
		return exitTooLarge
	case err != nil, !utf8.ValidString(text), strings.ContainsRune(text, '\x00'):
		return exitDamaged
	}
	if _, err := io.WriteString(os.Stdout, text); err != nil {
		return exitDamaged
	}
	return 0
}
