package engine

import (
	"context"
	_ "embed"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	ort "github.com/yalue/onnxruntime_go"

	"postpock/internal/host"
)

const workerFlag = "--gpu-worker"

type GPUDevice struct {
	UUID, Name, Dir, Version string
}

type start struct {
	Device GPUDevice
	Spec   Spec
}

type request struct {
	Feed              feed
	Vision            bool
	Output, Dimension int
}

type response struct {
	Rows  [][]float32
	Error string
}

// Sessions live in a child per model. Tokenization and image decoding stay
// in the parent, so only prepared input tensors and embeddings cross the pipe.
type worker struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	encode *gob.Encoder
	decode *gob.Decoder
}

func launch(ctx context.Context, d GPUDevice, spec Spec) (*worker, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("%w: locate worker: %w", ErrGPU, err)
	}
	if d.UUID == "" || !filepath.IsAbs(d.Dir) {
		return nil, fmt.Errorf("%w: missing device or runtime directory", ErrGPU)
	}
	cmd := exec.Command(exe, workerFlag)
	host.HideWindow(cmd)
	// CUDA resolves the UUID afresh for every child. Its only device is
	// ordinal 0, even after hot-plugging or reordering other adapters.
	cmd.Env = append(os.Environ(), "CUDA_VISIBLE_DEVICES="+d.UUID, "PATH="+d.Dir+";"+filepath.Dir(d.Dir)+";"+os.Getenv("PATH"))
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: input pipe: %w", ErrGPU, err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, fmt.Errorf("%w: output pipe: %w", ErrGPU, err)
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, fmt.Errorf("%w: start worker: %w", ErrGPU, err)
	}
	w := &worker{cmd, in, gob.NewEncoder(in), gob.NewDecoder(out)}
	if _, err := w.exchange(ctx, start{d, spec}); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *worker) close() {
	w.input.Close()
	timeout := time.AfterFunc(5*time.Second, func() { _ = w.cmd.Process.Kill() })
	defer timeout.Stop()
	_ = w.cmd.Wait()
}

func (w *worker) exchange(ctx context.Context, msg any) ([][]float32, error) {
	// Cancellation also interrupts a stuck native load or CUDA call.
	wait, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	done := make(chan struct{})
	stop := context.AfterFunc(wait, func() { _ = w.cmd.Process.Kill(); close(done) })
	var reply response
	err := w.encode.Encode(msg)
	if err == nil {
		err = w.decode.Decode(&reply)
	}
	if !stop() {
		<-done
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if wait.Err() != nil {
		return nil, fmt.Errorf("%w: worker timed out", ErrGPU)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: worker communication: %w", ErrGPU, err)
	}
	if reply.Error != "" {
		return nil, fmt.Errorf("%w: %s", ErrGPU, reply.Error)
	}
	return reply.Rows, nil
}

func (m *model) run(ctx context.Context, f feed, vision bool, output, dimension int) ([][]float32, error) {
	if m.worker != nil {
		rows, err := m.worker.exchange(ctx, request{f, vision, output, dimension})
		if err != nil {
			m.close()
		}
		return rows, err
	}
	g := m.text
	if vision {
		g = m.vision
	}
	return g.run(ctx, f, output, dimension)
}

func VerifyGPU(ctx context.Context, d GPUDevice) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	w, err := launch(ctx, d, Spec{})
	if err != nil {
		return err
	}
	w.close()
	return nil
}

func IsWorker() bool { return len(os.Args) == 2 && os.Args[1] == workerFlag }

func RunWorker() int {
	dec, enc := gob.NewDecoder(os.Stdin), gob.NewEncoder(os.Stdout)
	var cfg start
	if dec.Decode(&cfg) != nil {
		return 1
	}
	fail := func(err error) int {
		_ = enc.Encode(response{Error: err.Error()})
		return 1
	}
	release, err := host.AddDLLDirectory(filepath.Dir(cfg.Device.Dir))
	if err != nil {
		return fail(err)
	}
	defer release()
	version, err := acquireRuntime(filepath.Join(cfg.Device.Dir, "onnxruntime.dll"))
	if err != nil {
		return fail(err)
	}
	defer releaseRuntime()
	if version != cfg.Device.Version {
		return fail(fmt.Errorf("unexpected GPU runtime version %s", version))
	}
	m := &model{Spec: cfg.Spec}
	ctx := context.Background()
	if m.ID == "" {
		err = convolution()
	} else {
		err = m.open(ctx, 1, true)
	}
	if err != nil {
		return fail(err)
	}
	defer m.close()
	if enc.Encode(response{}) != nil {
		return 1
	}
	if m.ID == "" {
		return 0
	}
	for {
		var req request
		if err := dec.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return 0
			}
			return 1
		}
		rows, err := m.run(ctx, req.Feed, req.Vision, req.Output, req.Dimension)
		if err != nil {
			return fail(err)
		}
		if enc.Encode(response{Rows: rows}) != nil {
			return 1
		}
	}
}

func enableCUDA(opts *ort.SessionOptions) error {
	cuda, err := ort.NewCUDAProviderOptions()
	if err != nil {
		return err
	}
	defer cuda.Destroy()
	if err := cuda.Update(map[string]string{"device_id": "0", "use_tf32": "0"}); err != nil {
		return err
	}
	return opts.AppendExecutionProviderCUDA(cuda)
}

// Conv(x,w) has two dynamic inputs so constant folding cannot bypass CUDA.
// x and w are [1,1,2,2], y is [1,1,1,1]. ONNX IR 8, opset 17.
//
//go:embed conv.onnx
var conv []byte

func convolution() error {
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return err
	}
	defer opts.Destroy()
	if err := enableCUDA(opts); err != nil {
		return err
	}
	if err := opts.AddSessionConfigEntry("session.disable_cpu_ep_fallback", "1"); err != nil {
		return err
	}
	x, err := ort.NewTensor(ort.Shape{1, 1, 2, 2}, []float32{1, 2, 3, 4})
	if err != nil {
		return err
	}
	defer x.Destroy()
	y, err := ort.NewEmptyTensor[float32](ort.Shape{1, 1, 1, 1})
	if err != nil {
		return err
	}
	defer y.Destroy()
	s, err := ort.NewAdvancedSessionWithONNXData(conv, []string{"x", "w"}, []string{"y"}, []ort.Value{x, x}, []ort.Value{y}, opts)
	if err != nil {
		return err
	}
	defer s.Destroy()
	if err := s.Run(); err != nil {
		return err
	}
	if got := y.GetData()[0]; got != 30 {
		return fmt.Errorf("GPU convolution returned %v, expected 30", got)
	}
	return nil
}
