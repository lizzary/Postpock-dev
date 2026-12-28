package browser

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/config"
)

// Keep these in step with playwright-go. The digests come from npm dist.integrity
// and the Node release's SHASUMS256.txt, independent of the configured mirrors.
const (
	driverVersion = "1.64.1"
	nodeVersion   = "24.21.0"
	coreIntegrity = "BC4s8y6SEVA6Q1rSxZTto8hI1KUI3xXlHGZgvGqP4IqPdI/a6FX9H29IDNz7vKo9l21b6LfYosScPL6M3xxyDQ=="
	nodeSHA256    = "ba4e6d110e8c1592a1ecd390f6b05f3da124b13871a5be62b341a07a853c6c32"
)

type Manager struct {
	dir, choice, npm, node string
	mu                     sync.Mutex
	pending                *installation
}

func New(programDir string, cfg config.Config) *Manager {
	return &Manager{
		dir:    driverDir(programDir),
		choice: cfg.Browser.Choice,
		npm:    strings.TrimRight(cfg.Sources.NPM, "/"),
		node:   strings.TrimRight(cfg.Sources.Node, "/"),
	}
}

func driverDir(programDir string) string {
	return filepath.Join(programDir, "dependence", "playwright", driverVersion)
}

// DriverInstalled reports local availability without starting the driver.
func DriverInstalled(programDir string) bool { return installed(driverDir(programDir)) }

// The binding has a process-wide logger. Set it once, before starting any
// driver, so failed navigations cannot log an unredacted URL.
var initDriver = sync.OnceValue(func() error {
	driver, err := pw.NewDriver(&pw.RunOptions{Logger: slog.New(slog.DiscardHandler)})
	if err != nil || driver.Version != driverVersion {
		return errors.New("incompatible Playwright driver version")
	}
	return nil
})

func checkDriver() error {
	// Avoid bypassing the verified binaries or tracing the raw session protocol.
	for _, key := range []string{"PLAYWRIGHT_NODEJS_PATH", "PLAYWRIGHT_CLI_PATH", "DEBUGP"} {
		if os.Getenv(key) != "" {
			return fmt.Errorf("incompatible Playwright environment: %s", key)
		}
	}
	return initDriver()
}

func installed(dir string) bool {
	for _, name := range []string{"node.exe", "package/cli.js", "package/lib/coreBundle.js"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

type installation struct {
	cancel         context.CancelFunc
	done           chan struct{}
	waiters        int
	err            error
	current, total atomic.Int64
}

// Prepare shares a single download between simultaneous platform sign-ins.
// Each waiter reports its own progress and may cancel independently.
func (m *Manager) Prepare(ctx context.Context, progress func(int64, int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkDriver(); err != nil {
		return err
	}
	m.mu.Lock()
	if installed(m.dir) {
		m.mu.Unlock()
		return nil
	}
	job := m.pending
	if job == nil {
		download, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		job = &installation{done: make(chan struct{}), cancel: cancel}
		m.pending = job
		go func() {
			defer cancel()
			job.err = m.install(download, job)
			close(job.done)
		}()
	}
	job.waiters++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		job.waiters--
		last := job.waiters == 0
		if last {
			m.pending = nil
			job.cancel()
		}
		m.mu.Unlock()
		if last {
			<-job.done
		}
	}()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	report := func() {
		if progress != nil {
			progress(job.current.Load(), job.total.Load())
		}
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-job.done:
			report()
			return job.err
		case <-tick.C:
			report()
		}
	}
}

func (m *Manager) install(ctx context.Context, job *installation) error {
	parent := filepath.Dir(m.dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	archive := filepath.Join(staging, "core.tgz")
	core := sha512.New()
	if err := job.download(ctx, m.npm+"/playwright-core/-/playwright-core-"+driverVersion+".tgz", archive, core, 32<<20, false); err != nil {
		return fmt.Errorf("download playwright-core: %w", err)
	}
	if base64.StdEncoding.EncodeToString(core.Sum(nil)) != coreIntegrity {
		return errors.New("playwright-core checksum mismatch")
	}
	if err := unpack(ctx, archive, staging); err != nil {
		return fmt.Errorf("unpack playwright-core: %w", err)
	}
	if err := os.Remove(archive); err != nil {
		return err
	}

	node := sha256.New()
	if err := job.download(ctx, m.node+"/v"+nodeVersion+"/win-x64/node.exe", filepath.Join(staging, "node.exe"), node, 128<<20, true); err != nil {
		return fmt.Errorf("download node: %w", err)
	}
	if hex.EncodeToString(node.Sum(nil)) != nodeSHA256 || !installed(staging) {
		return errors.New("invalid Playwright installation")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Both upstream artifacts are verified. Let the binding check the CLI
	// version and apply its own bundle compatibility patch before publication.
	if err := pw.Install(&pw.RunOptions{DriverDirectory: staging, SkipInstallBrowsers: true}); err != nil {
		return errors.New("validate Playwright driver")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(staging, m.dir); err != nil && !installed(m.dir) {
		return fmt.Errorf("publish Playwright driver: %w", err)
	}
	return nil
}

func (job *installation) Write(p []byte) (int, error) {
	job.current.Add(int64(len(p)))
	return len(p), nil
}

func (job *installation) download(ctx context.Context, address, path string, digest hash.Hash, limit int64, last bool) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return errors.New("download exceeds size limit")
	}
	if last && resp.ContentLength > 0 {
		job.total.Store(job.current.Load() + resp.ContentLength)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(io.MultiWriter(file, digest, job), io.LimitReader(resp.Body, limit+1))
	err = errors.Join(err, file.Close())
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("download exceeds size limit")
	}
	if last {
		job.total.Store(job.current.Load())
	}
	return nil
}

func unpack(ctx context.Context, archive, dir string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	entries := tar.NewReader(gz)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.Typeflag != tar.TypeReg {
			continue
		}
		relative, err := filepath.Localize(entry.Name)
		if err != nil || !strings.HasPrefix(entry.Name, "package/") {
			return errors.New("invalid playwright-core path")
		}
		name := filepath.Join(dir, relative)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, entries)
		if err := errors.Join(err, out.Close()); err != nil {
			return err
		}
	}
}
