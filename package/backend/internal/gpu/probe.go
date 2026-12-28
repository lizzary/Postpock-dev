// Package gpu checks the host and manages the optional CUDA distribution.
// Only disposable child processes ever load GPU libraries.
package gpu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"postpock/internal/engine"
	"postpock/internal/host"
)

const probeFlag = "--probe-gpu"

type Step struct {
	Status   string `json:"status"`
	Version  string `json:"version,omitempty"`
	Required string `json:"required"`
	Reason   string `json:"reason,omitempty"`
}

type Adapter struct {
	UUID      string `json:"uuid"`
	Name      string `json:"name"`
	Memory    uint64 `json:"memory"`
	Compute   string `json:"compute"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type State struct {
	Preference
	Adapters      []Adapter `json:"adapters"`
	Driver        Step      `json:"driver"`
	CUDA          Step      `json:"cuda"`
	CuDNN         Step      `json:"cudnn"`
	Runtime       Step      `json:"runtime"`
	CUDAMajor     int       `json:"cudaMajor"`
	DownloadBytes int64     `json:"downloadBytes"`
	Installed     bool      `json:"installed"`
}

func initial() State {
	return State{
		Preference: Preference{Devices: []string{}}, Adapters: []Adapter{},
		Driver:  Step{Status: "pending", Required: "NVIDIA CUDA driver"},
		CUDA:    Step{Status: "pending", Required: "12.x >= 12.8 or 13.x"},
		CuDNN:   Step{Status: "pending", Required: "9"},
		Runtime: Step{Status: "pending", Required: "ONNX Runtime GPU"},
	}
}

func (s *Step) fail(err error) {
	s.Status, s.Reason = "failed", err.Error()
}

func (s *Step) pass(version string) {
	s.Status, s.Version, s.Reason = "passed", version, ""
}

func IsWorker() bool { return engine.IsWorker() || len(os.Args) == 2 && os.Args[1] == probeFlag }

func RunWorker() int {
	if engine.IsWorker() {
		return engine.RunWorker()
	}
	root, err := windows.GetSystemDirectory()
	if err != nil {
		return 1
	}
	dirs := append([]string{root}, filepath.SplitList(os.Getenv("PATH"))...)
	if json.NewEncoder(os.Stdout).Encode(inspect(root, dirs)) != nil {
		return 1
	}
	return 0
}

func probe(ctx context.Context) (State, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		return State{}, err
	}
	cmd := exec.CommandContext(ctx, exe, probeFlag)
	host.HideWindow(cmd)
	var state State
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return State{}, ctx.Err()
	}
	if err != nil {
		return State{}, fmt.Errorf("GPU probe: %w", err)
	}
	if err := json.Unmarshal(out, &state); err != nil {
		return State{}, fmt.Errorf("GPU probe output: %w", err)
	}
	return state, nil
}

// Never resolve DLLs against a relative PATH entry or the working directory.
// The probe process owns these handles for its short lifetime.
func library(dirs []string, name string) (*windows.DLL, error) {
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		dll, err := host.PreloadDLL(path)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", name, err)
		}
		return dll, nil
	}
	return nil, fmt.Errorf("%s missing", name)
}

//go:uintptrescapes
func invoke(dll *windows.DLL, name string, args ...uintptr) error {
	fn, err := dll.FindProc(name)
	if err != nil {
		return err
	}
	ret, _, _ := fn.Call(args...)
	if (name == "cuInit" || name == "cuDeviceGetCount") && ret == 100 {
		return errors.New("no NVIDIA CUDA devices found")
	}
	if int32(ret) != 0 {
		return fmt.Errorf("%s failed (status %d)", name, int32(ret))
	}
	return nil
}

func number(dll *windows.DLL, name string) (int, error) {
	fn, err := dll.FindProc(name)
	if err != nil {
		return 0, err
	}
	n, _, _ := fn.Call()
	return int(n), nil
}

func describe(driver *windows.DLL, ordinal int) (Adapter, int32, error) {
	var device, major, minor int32
	var label [256]byte
	var uuid [16]byte
	var a Adapter
	if err := invoke(driver, "cuDeviceGet", uintptr(unsafe.Pointer(&device)), uintptr(ordinal)); err != nil {
		return a, 0, err
	}
	id := uintptr(device)
	if err := invoke(driver, "cuDeviceGetName", uintptr(unsafe.Pointer(&label)), uintptr(len(label)), id); err != nil {
		return a, 0, err
	}
	a.Name = string(bytes.TrimRight(label[:], "\x00"))
	if err := invoke(driver, "cuDeviceTotalMem_v2", uintptr(unsafe.Pointer(&a.Memory)), id); err != nil {
		return a, 0, err
	}
	if err := invoke(driver, "cuDeviceGetAttribute", uintptr(unsafe.Pointer(&major)), 75, id); err != nil {
		return a, 0, err
	}
	if err := invoke(driver, "cuDeviceGetAttribute", uintptr(unsafe.Pointer(&minor)), 76, id); err != nil {
		return a, 0, err
	}
	a.Compute = fmt.Sprintf("%d.%d", major, minor)
	if err := invoke(driver, "cuDeviceGetUuid_v2", uintptr(unsafe.Pointer(&uuid)), id); err != nil {
		return a, 0, err
	}
	a.UUID = fmt.Sprintf("GPU-%x-%x-%x-%x-%x", uuid[:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:])
	return a, device, nil
}

func exercise(driver, dnn *windows.DLL, device int32) error {
	// CUDA's current context belongs to the OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var ctx, handle uintptr
	if err := invoke(driver, "cuCtxCreate_v2", uintptr(unsafe.Pointer(&ctx)), 0, uintptr(device)); err != nil {
		return err
	}
	defer invoke(driver, "cuCtxDestroy_v2", ctx)
	if err := invoke(dnn, "cudnnCreate", uintptr(unsafe.Pointer(&handle))); err != nil {
		return err
	}
	return invoke(dnn, "cudnnDestroy", handle)
}

func version(n int32) string { return fmt.Sprintf("%d.%d", n/1000, n%1000/10) }

func toolkit(dirs []string, major int) (string, error) {
	rt, err := library(dirs, fmt.Sprintf("cudart64_%d.dll", major))
	if err != nil {
		return "", err
	}
	var n int32
	if err := invoke(rt, "cudaRuntimeGetVersion", uintptr(unsafe.Pointer(&n))); err != nil {
		return "", err
	}
	if int(n/1000) != major || n < 12080 {
		return "", fmt.Errorf("unsupported CUDA runtime %s", version(n))
	}
	for _, name := range []string{fmt.Sprintf("cublasLt64_%d.dll", major), fmt.Sprintf("cublas64_%d.dll", major), fmt.Sprintf("cufft64_%d.dll", major-1)} {
		if _, err := library(dirs, name); err != nil {
			return "", err
		}
	}
	return version(n), nil
}

func inspect(system string, dirs []string) State {
	state := initial()
	driver, err := library([]string{system}, "nvcuda.dll")
	if err == nil {
		err = invoke(driver, "cuInit", 0)
	}
	var count, supported int32
	if err == nil {
		err = invoke(driver, "cuDeviceGetCount", uintptr(unsafe.Pointer(&count)))
	}
	if err == nil {
		err = invoke(driver, "cuDriverGetVersion", uintptr(unsafe.Pointer(&supported)))
	}
	if err != nil {
		state.Driver.fail(err)
		return state
	}
	if count < 1 {
		state.Driver.fail(errors.New("no NVIDIA CUDA devices found"))
		return state
	}
	handles := make([]int32, count)
	for i := range int(count) {
		a, h, err := describe(driver, i)
		if err != nil {
			a.Reason = err.Error()
		}
		handles[i] = h
		state.Adapters = append(state.Adapters, a)
	}
	if !slices.ContainsFunc(state.Adapters, func(a Adapter) bool { return a.UUID != "" }) {
		state.Driver.fail(errors.New("cannot identify any GPU"))
		return state
	}
	state.Driver.pass(version(supported))

	// A CUDA 12 and a CUDA 13 installation can coexist. cuDNN reports
	// its own build target despite sharing the same DLL name across both.
	available := map[int]string{}
	problems := map[int]error{}
	for _, major := range []int{12, 13} {
		v, err := toolkit(dirs, major)
		if err != nil {
			problems[major] = err
			continue
		}
		available[major] = v
		state.CUDA.pass(v)
	}
	if len(available) == 0 {
		state.CUDA.fail(errors.Join(problems[12], problems[13]))
		return state
	}
	dnn, err := library(dirs, "cudnn64_9.dll")
	if err != nil {
		state.CuDNN.fail(err)
		return state
	}
	build, err := number(dnn, "cudnnGetCudartVersion")
	if err != nil {
		state.CuDNN.fail(err)
		return state
	}
	major := build / 1000
	if major != 12 && major != 13 {
		state.CuDNN.fail(fmt.Errorf("unsupported cuDNN CUDA target %d", build))
		return state
	}
	state.CUDAMajor = major
	dist := packages[major]
	state.Runtime.Required = dist.version
	state.DownloadBytes = dist.size
	if int(supported/1000) < major {
		state.Driver.Required = fmt.Sprintf("NVIDIA CUDA %d driver", major)
		state.Driver.fail(fmt.Errorf("driver supports CUDA %s", version(supported)))
		return state
	}
	if err := problems[major]; err != nil {
		state.CUDA.Required = map[int]string{12: "12.x >= 12.8", 13: "13.x"}[major]
		state.CUDA.fail(fmt.Errorf("cuDNN requires CUDA %d: %w", major, err))
		return state
	}
	state.CUDA.pass(available[major])
	v, err := number(dnn, "cudnnGetVersion")
	if err != nil {
		state.CuDNN.fail(err)
		return state
	}
	if v/10000 != 9 {
		state.CuDNN.fail(fmt.Errorf("unsupported cuDNN %d", v))
		return state
	}
	for _, part := range strings.Fields("graph ops heuristic engines_precompiled engines_runtime_compiled cnn") {
		if _, err := library(dirs, "cudnn_"+part+"64_9.dll"); err != nil {
			state.CuDNN.fail(err)
			return state
		}
	}
	valid := 0
	for i := range state.Adapters {
		a := &state.Adapters[i]
		if a.Reason != "" {
			continue
		}
		if err := exercise(driver, dnn, handles[i]); err != nil {
			a.Reason = err.Error()
			continue
		}
		valid++
	}
	if valid == 0 {
		state.CuDNN.fail(errors.New("unable to create CUDA context and cuDNN handle on any device"))
		return state
	}
	state.CuDNN.pass(fmt.Sprintf("%d.%d.%d", v/10000, v%10000/100, v%100))
	return state
}
