package gpu

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"postpock/internal/engine"
	"postpock/internal/host"
	"postpock/internal/tasks"
)

type distribution struct {
	version, hash string
	size          int64
}

// Microsoft.ML.OnnxRuntime.Gpu.Windows, not the multi-platform metapackage.
var packages = map[int]distribution{
	12: {"1.26.0", "2820b8cca24b7c2817f28aa6ea8774a5c519295caa7447b86d190c7079aabf0f", 187934177},
	13: {"1.27.0", "20da5e7a22409e77bb8f7796920fe0931da16741a61037f0138ec812072e71f8", 206656242},
}

var runtimeFiles = []string{"onnxruntime.dll", "onnxruntime_providers_shared.dll", "onnxruntime_providers_cuda.dll", "LICENSE", "ThirdPartyNotices.txt"}

type stamp struct {
	Size     int64 `json:"size"`
	Modified int64 `json:"modified"`
}

type receipt struct {
	CUDA     int              `json:"cuda"`
	Hash     string           `json:"sha256"`
	Files    map[string]stamp `json:"files"`
	Verified []string         `json:"verified"`
}

func installed(dir string) *receipt {
	b, err := os.ReadFile(filepath.Join(dir, "installed.json"))
	var r receipt
	if err != nil || json.Unmarshal(b, &r) != nil || len(r.Verified) == 0 || r.Hash == "" || r.Hash != packages[r.CUDA].hash {
		return nil
	}
	for _, name := range runtimeFiles {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() || r.Files[name] != (stamp{info.Size(), info.ModTime().UnixNano()}) {
			return nil
		}
	}
	return &r
}

func (d distribution) fetch(ctx context.Context, base string, file *os.File, progress func(int64)) error {
	const pkg = "microsoft.ml.onnxruntime.gpu.windows"
	address := fmt.Sprintf("%s/%s/%s/%s.%s.nupkg", base, pkg, d.version, pkg, d.version)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	const idle = 90 * time.Second
	timer := time.AfterFunc(idle, cancel)
	defer timer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if u, ok := errors.AsType[*url.Error](err); ok {
			err = u.Err
		}
		return tasks.Fail("network", fmt.Errorf("download GPU runtime: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return tasks.Fail("network", fmt.Errorf("GPU runtime: HTTP %d", resp.StatusCode))
	}
	if resp.ContentLength >= 0 && resp.ContentLength != d.size {
		return tasks.Fail("checksum", errors.New("unexpected GPU runtime size"))
	}
	hash := sha256.New()
	out := io.MultiWriter(file, hash)
	var last time.Time
	var total int64
	buf := make([]byte, 256<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > d.size {
				return tasks.Fail("checksum", errors.New("oversized GPU runtime"))
			}
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
			timer.Reset(idle)
			if total == d.size || time.Since(last) >= 200*time.Millisecond {
				last = time.Now()
				progress(total)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return tasks.Fail("network", err)
		}
	}
	if total != d.size || hex.EncodeToString(hash.Sum(nil)) != d.hash {
		return tasks.Fail("checksum", errors.New("GPU runtime checksum mismatch"))
	}
	return nil
}

func extract(entry string, z *zip.Reader, path string) (stamp, error) {
	if filepath.Ext(entry) == ".dll" {
		entry = "runtimes/win-x64/native/" + entry
	}
	in, err := z.Open(entry)
	if err != nil {
		return stamp{}, err
	}
	defer in.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return stamp{}, err
	}
	size, err := io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return stamp{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return stamp{}, err
	}
	return stamp{size, info.ModTime().UnixNano()}, nil
}

func (m *Manager) stage(ctx context.Context, t *tasks.Task, dir string, s *State) error {
	d := packages[s.CUDAMajor]
	archive := filepath.Join(dir, "runtime.nupkg")
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	t.Progress("downloading", 0, d.size)
	if err := d.fetch(ctx, m.base, f, func(n int64) { t.Progress("downloading", n, d.size) }); err != nil {
		return err
	}
	t.Progress("verifying", d.size, d.size)
	z, err := zip.NewReader(f, d.size)
	if err != nil {
		return err
	}
	r := receipt{CUDA: s.CUDAMajor, Hash: d.hash, Files: map[string]stamp{}}
	for _, name := range runtimeFiles {
		if err := ctx.Err(); err != nil {
			return err
		}
		r.Files[name], err = extract(name, z, filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("extract GPU %s: %w", name, err)
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Remove(archive); err != nil {
		return err
	}

	// Verify each card independently. A failed card cannot invalidate
	// another one's successful convolution, nor be selected for inference.
	var failures []error
	for i := range s.Adapters {
		a := &s.Adapters[i]
		if a.Reason != "" {
			continue
		}
		device := engine.GPUDevice{UUID: a.UUID, Name: a.Name, Dir: dir, Version: d.version}
		err := engine.VerifyGPU(ctx, device)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			a.Reason = err.Error()
			failures = append(failures, fmt.Errorf("%s: %w", a.Name, err))
			continue
		}
		a.Available = true
		r.Verified = append(r.Verified, a.UUID)
	}
	if len(r.Verified) == 0 {
		return fmt.Errorf("%w: CUDA convolution failed: %v", ErrUnavailable, errors.Join(failures...))
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := host.ReplaceFile(filepath.Join(dir, "installed.json"), b); err != nil {
		return err
	}
	s.Runtime.pass(d.version)
	s.Installed = true
	return nil
}

func (m *Manager) install(ctx context.Context, t *tasks.Task) error {
	// Do not trust a stale user-initiated check after drivers or CUDA changed.
	t.Progress("checking", 0, 0)
	s, err := probe(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if s.CuDNN.Status != "passed" {
		m.mu.Lock()
		s.Preference = m.Snapshot().Preference
		s.Installed = installed(m.dir) != nil
		m.apply(s)
		m.mu.Unlock()
		return fmt.Errorf("%w: CUDA or cuDNN check failed", ErrUnavailable)
	}
	parent := filepath.Dir(m.dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".gpu-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := m.stage(ctx, t, stage, &s); err != nil {
		if errors.Is(err, ErrUnavailable) && !m.state.Load().Installed {
			m.mu.Lock()
			s.Preference = m.Snapshot().Preference
			s.Runtime.fail(err)
			m.state.Store(&s)
			m.mu.Unlock()
		}
		return err
	}
	t.Progress("installing", s.DownloadBytes, s.DownloadBytes)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := t.Commit(); err != nil {
		return err
	}
	old := m.Snapshot()
	s.Preference = old.Preference
	// Wait out in-flight inference, then stop the child DLL owners. During
	// replacement an enabled GPU may not silently fall back to the CPU.
	if old.Enabled {
		m.engine.SetGPU(map[string]engine.GPUDevice{})
	}
	backup := stage + ".old"
	err = os.Rename(m.dir, backup)
	replacing := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		m.apply(old)
		return err
	}
	if err := os.Rename(stage, m.dir); err != nil {
		if replacing {
			err = errors.Join(err, os.Rename(backup, m.dir))
		}
		m.apply(old)
		return err
	}
	m.apply(s)
	if replacing {
		return os.RemoveAll(backup)
	}
	return nil
}
