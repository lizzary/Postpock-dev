package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"

	"postpock/internal/host"
)

// The Go binding has a single process-wide allocator and DLL handle.
var environment struct {
	sync.Mutex
	path  string
	users int
}

func acquireRuntime(path string) (string, error) {
	environment.Lock()
	defer environment.Unlock()
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if environment.users == 0 {
		h, err := host.PreloadDLL(path)
		if err != nil {
			return "", err
		}
		defer h.Release()
		ort.SetSharedLibraryPath(path)
		if err := ort.InitializeEnvironment(ort.WithLogLevelError()); err != nil {
			return "", err
		}
		environment.path = path
	} else if environment.path != path {
		return "", errors.New("another ONNX Runtime is already initialized")
	}
	environment.users++
	return ort.GetVersion(), nil
}

func releaseRuntime() error {
	environment.Lock()
	defer environment.Unlock()
	environment.users--
	if environment.users == 0 {
		return ort.DestroyEnvironment()
	}
	return nil
}

type graph struct {
	session         *ort.DynamicAdvancedSession
	inputs, outputs []ort.InputOutputInfo
}

func openGraph(ctx context.Context, path string, threads int, cuda bool, modelID string, names ...string) (*graph, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer o.Destroy()
	if err := o.SetIntraOpNumThreads(threads); err != nil {
		return nil, err
	}
	if err := o.SetInterOpNumThreads(1); err != nil {
		return nil, err
	}
	if cuda {
		// Higher CUDA fusion levels move this FP16 graph below the required
		// 0.999 CPU agreement on a multilingual query (see TestGPUModels).
		if modelID == "qwen3_4b" {
			if err := o.SetGraphOptimizationLevel(ort.GraphOptimizationLevelEnableBasic); err != nil {
				return nil, err
			}
		}
		if err := enableCUDA(o); err != nil {
			return nil, err
		}
	}
	if modelID == "siglip2_224" {
		// ORT 1.26 leaves an invalid cast in the joint SigLIP FP16 graph.
		if err := o.AddSessionConfigEntry("optimization.disable_specified_optimizers", "SimplifiedLayerNormFusion"); err != nil {
			return nil, err
		}
	}
	inputs, outputs, err := ort.GetInputOutputInfoWithOptions(path, o)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inNames := make([]string, len(inputs))
	for i, p := range inputs {
		inNames[i] = p.Name
	}
	g := &graph{inputs: inputs}
	for _, name := range names {
		for _, p := range outputs {
			if p.Name == name {
				g.outputs = append(g.outputs, p)
				break
			}
		}
	}
	if len(g.outputs) != len(names) {
		return nil, fmt.Errorf("expected outputs %q in %s", names, path)
	}
	// Request only embedding outputs. In particular Qwen does not need the
	// 56 present-key/value tensors from this single forward pass.
	g.session, err = ort.NewDynamicAdvancedSession(path, inNames, names, o)
	if err != nil {
		return nil, err
	}
	return g, nil
}

type feed struct {
	Batch, Length, Edge  int
	IDs, Mask, Positions []int64
	Pixels               []float32
	PatchMask            []int32
	SpatialShapes        []int64
}

func (f feed) value(p ort.InputOutputInfo) (ort.Value, error) {
	var values []int64
	switch p.Name {
	case "input_ids", "text":
		values = f.IDs
	case "attention_mask":
		values = f.Mask
	case "position_ids":
		values = f.Positions
	case "pixel_attention_mask":
		return ort.NewTensor(ort.Shape{1, int64(len(f.PatchMask))}, f.PatchMask)
	case "spatial_shapes":
		return ort.NewTensor(ort.Shape{1, 2}, f.SpatialShapes)
	case "pixel_values", "image":
		if f.PatchMask != nil {
			return ort.NewTensor(ort.Shape{1, int64(len(f.PatchMask)), fgPatchValues}, f.Pixels)
		}
		side := int64(f.Edge)
		return ort.NewTensor(ort.Shape{1, 3, side, side}, f.Pixels)
	default:
		d := p.Dimensions
		if !strings.HasPrefix(p.Name, "past_key_values.") || len(d) != 4 || d[1] <= 0 || d[3] <= 0 {
			return nil, fmt.Errorf("unsupported model input %s", p.Name)
		}
		shape := ort.Shape{int64(f.Batch), d[1], 0, d[3]}
		switch p.DataType {
		case ort.TensorElementDataTypeFloat:
			return ort.NewEmptyTensor[float32](shape)
		case ort.TensorElementDataTypeFloat16:
			// The wrapper requires a nonempty backing buffer even for 0 tokens.
			return ort.NewCustomDataTensor(shape, make([]byte, 2), p.DataType)
		}
		return nil, fmt.Errorf("unsupported cache type %s", p.DataType)
	}
	shape := ort.Shape{int64(f.Batch), int64(f.Length)}
	switch p.DataType {
	case ort.TensorElementDataTypeInt64:
		return ort.NewTensor(shape, values)
	case ort.TensorElementDataTypeInt32:
		ids := make([]int32, len(values))
		for i, v := range values {
			ids[i] = int32(v)
		}
		return ort.NewTensor(shape, ids)
	default:
		return nil, fmt.Errorf("unsupported integer type %s", p.DataType)
	}
}

func (f feed) output(p ort.InputOutputInfo) (ort.Value, error) {
	shape := p.Dimensions.Clone()
	if len(shape) != 2 && len(shape) != 3 {
		return nil, fmt.Errorf("invalid embedding dimensions %v", shape)
	}
	shape[0] = int64(f.Batch)
	if len(shape) == 3 {
		shape[1] = int64(f.Length)
	}
	if err := shape.Validate(); err != nil {
		return nil, err
	}
	switch p.DataType {
	case ort.TensorElementDataTypeFloat:
		return ort.NewEmptyTensor[float32](shape)
	case ort.TensorElementDataTypeFloat16:
		// Auto-allocated custom outputs in v1.31 copy only one byte per
		// element. Supply the full two-byte backing store ourselves.
		return ort.NewCustomDataTensor(shape, make([]byte, 2*shape.FlattenedSize()), p.DataType)
	default:
		return nil, fmt.Errorf("unsupported embedding type %s", p.DataType)
	}
}

func (g *graph) run(ctx context.Context, f feed, output, dimension int) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inputs, outputs := make([]ort.Value, len(g.inputs)), make([]ort.Value, len(g.outputs))
	for i, p := range g.inputs {
		v, err := f.value(p)
		if err != nil {
			return nil, fmt.Errorf("input %s: %w", p.Name, err)
		}
		defer v.Destroy()
		inputs[i] = v
	}
	for i, p := range g.outputs {
		v, err := f.output(p)
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", p.Name, err)
		}
		defer v.Destroy()
		outputs[i] = v
	}
	opts, err := ort.NewRunOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = opts.Terminate()
		close(done)
	})
	err = g.session.RunWithOptions(inputs, outputs, opts)
	if !stop() {
		<-done
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return embeddings(outputs[output], dimension)
}

// Qwen returns [batch, sequence, hidden], image models [batch, hidden]. Qwen's
// left padding puts the last valid token in the final row for every sample.
func embeddings(value ort.Value, dimension int) ([][]float32, error) {
	shape := value.GetShape()
	width := int(shape[len(shape)-1])
	if dimension <= 0 || dimension > width {
		return nil, fmt.Errorf("embedding dimension %d exceeds output width %d", dimension, width)
	}
	rows := make([][]float32, shape[0])
	stride := int(shape.FlattenedSize()) / len(rows)
	for i := range rows {
		start := (i+1)*stride - width
		row := make([]float32, dimension)
		switch v := value.(type) {
		case *ort.Tensor[float32]:
			copy(row, v.GetData()[start:start+dimension])
		case *ort.CustomDataTensor:
			raw := v.GetData()[2*start:]
			for j := range row {
				row[j] = half(binary.LittleEndian.Uint16(raw[2*j:]))
			}
		}
		if err := normalize(row); err != nil {
			return nil, err
		}
		rows[i] = row
	}
	return rows, nil
}

func half(h uint16) float32 {
	sign := uint32(h>>15) << 31
	exp, frac := uint32(h>>10)&31, uint32(h&1023)
	switch exp {
	case 0:
		// Subnormals have no implicit leading 1.
		return math.Float32frombits(sign | math.Float32bits(float32(frac)*0x1p-24))
	case 31:
		return math.Float32frombits(sign | 0x7f800000 | frac<<13)
	default:
		return math.Float32frombits(sign | (exp+112)<<23 | frac<<13)
	}
}

func normalize(v []float32) error {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return errors.New("invalid embedding norm")
	}
	scale := 1 / math.Sqrt(sum)
	for i, x := range v {
		v[i] = float32(float64(x) * scale)
	}
	return nil
}
