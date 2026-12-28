"""Rebuild and verify the published Qwen3 0.6B block-int8 export."""

import argparse
import hashlib
import json
import shutil
from pathlib import Path

import numpy as np
import onnx
import onnxruntime as ort
from onnx import TensorProto as T, helper as H, numpy_helper as N
from onnxruntime.capi._pybind_state import quantize_matmul_8bits


EMBED = "model.embed_tokens.weight"
BLOCK = 32


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def verify(directory, spec):
    for entry in spec["files"]:
        path = directory / entry["path"]
        if path.stat().st_size != entry["size"] or sha(path) != entry["sha256"]:
            raise ValueError(f"File differs from the pinned export: {path}")


def quantize_weights(graph, source):
    linear = {node.input[1] for node in graph.node if node.op_type == "MatMul"}
    assert len(linear) == 196
    shapes = {}
    for tensor in list(graph.initializer):
        if tensor.data_type != T.FLOAT16:
            assert tensor.data_type == T.INT64 and not tensor.external_data
            continue

        name = tensor.name
        x = N.to_array(tensor, base_dir=str(source)).astype(np.float32)
        if name in linear:
            k, n = x.shape
            assert k % BLOCK == 0
            packed = np.zeros((n, k // BLOCK, BLOCK), np.uint8)
            scales = np.zeros((n, k // BLOCK), np.float32)
            zeros = np.zeros_like(scales, dtype=np.uint8)
            quantize_matmul_8bits(packed, x, scales, zeros, BLOCK, n, k, True)
            shapes[name] = (k, n)
            tensor.CopyFrom(N.from_array(packed, name + ".Q8"))
            graph.initializer.append(N.from_array(scales, name + ".scales"))
        elif name == EMBED:
            scales = np.max(np.abs(x), axis=1, keepdims=True) / 127
            scales[scales == 0] = 1
            np.divide(x, scales, out=x)
            np.rint(x, out=x)
            tensor.CopyFrom(N.from_array(x.astype(np.int8), name + ".Q8"))
            graph.initializer.append(N.from_array(scales, name + ".scales"))
        else:
            tensor.CopyFrom(N.from_array(x, name))
        del x
    assert set(shapes) == linear
    return shapes


def convert_nodes(graph, shapes):
    for info in list(graph.input) + list(graph.output) + list(graph.value_info):
        if info.type.tensor_type.elem_type == T.FLOAT16:
            info.type.tensor_type.elem_type = T.FLOAT

    nodes = []
    for node in graph.node:
        for attr in node.attribute:
            if attr.name == "to" and attr.i == T.FLOAT16:
                attr.i = T.FLOAT
            if attr.type == onnx.AttributeProto.TENSOR and attr.t.data_type == T.FLOAT16:
                attr.t.CopyFrom(N.from_array(N.to_array(attr.t).astype(np.float32), attr.t.name))

        if node.op_type == "MatMul":
            a, w = node.input
            k, n = shapes[w]
            nodes.append(H.make_node(
                "MatMulNBits", [a, w + ".Q8", w + ".scales"], list(node.output),
                name=node.name + ".Q8", domain="com.microsoft",
                K=k, N=n, bits=8, block_size=BLOCK, accuracy_level=4,
            ))
        elif node.op_type == "Gather" and node.input[0] == EMBED:
            # Only the token rows in the current batch become floats.
            idx = node.input[1]
            nodes.extend([
                H.make_node("Gather", [EMBED + ".Q8", idx], ["rows_q8"], axis=0, name="embed/rows"),
                H.make_node("Gather", [EMBED + ".scales", idx], ["rows_scale"], axis=0, name="embed/scales"),
                H.make_node("Cast", ["rows_q8"], ["rows_float"], to=T.FLOAT, name="embed/cast"),
                H.make_node("Mul", ["rows_float", "rows_scale"], list(node.output), name="embed/dequant"),
            ])
        else:
            nodes.append(node)
    del graph.node[:]
    graph.node.extend(nodes)
    assert not any(t.external_data or t.data_type == T.FLOAT16 for t in graph.initializer)
    assert sum(n.op_type == "MatMulNBits" for n in graph.node) == 196


def convert(src, stage):
    catalogue = Path(__file__).resolve().parents[1] / "internal/models/catalog.json"
    models = json.loads(catalogue.read_bytes())
    source = models["qwen3_06b"]
    verify(src, source)
    stage.mkdir(parents=True)

    model = onnx.load(src / "onnx/model_fp16.onnx", load_external_data=False)
    shapes = quantize_weights(model.graph, src / "onnx")
    convert_nodes(model.graph, shapes)
    model.producer_name = "PostPock Stage 7 block int8"
    model.producer_version = "1"
    H.set_model_props(model, {
        "source": source["repo"] + "@" + source["revision"],
        "quantization": "symmetric int8, K block 32, accuracy_level 4, per-row int8 embeddings",
    })
    out = stage / "model_int8.onnx"
    onnx.save(model, str(out))
    del model

    # The graph uses ORT's SimplifiedLayerNormalization in the default domain.
    opts = ort.SessionOptions()
    opts.intra_op_num_threads = 4
    session = ort.InferenceSession(str(out), sess_options=opts, providers=["CPUExecutionProvider"])
    assert len(session.get_inputs()) == 59 and len(session.get_outputs()) == 57
    assert all(v.type == "tensor(float)" for v in session.get_inputs()[3:] + session.get_outputs())
    shutil.copyfile(src / "tokenizer.json", stage / "tokenizer.json")
    published = models["qwen3_06b_int8"]
    verify(stage, published)
    print("Verified", published["repo"], published["revision"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="Directory containing tokenizer.json and onnx/")
    parser.add_argument("output", type=Path, help="New output directory")
    args = parser.parse_args()
    convert(args.source, args.output)
