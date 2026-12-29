# /// script
# requires-python = ">=3.11"
# dependencies = ["numpy==2.3.4", "onnx==1.24.0"]
# ///
"""Makes the models the Android app reads bills with, from PP-OCRv6 (PaddleOCR, Apache-2.0):

    uv run mobile/scripts/ocr/build.py

lines.onnx     finds the lines of text on a page
letters.onnx   reads one line
letters.txt    the letters it knows, in the order of its answer

The original reads 18,000 letters of 50 languages. Only the Latin ones are kept, and weights are
stored in half precision: 7 MB instead of 22, with the same result on bills.
"""

import hashlib
import re
import urllib.request
from pathlib import Path

import numpy as np
import onnx
from onnx import TensorProto, helper, numpy_helper

SOURCE = "https://huggingface.co/PaddlePaddle"
LINES = ("PP-OCRv6_tiny_det_onnx", "2ba1506c0380b8f0b03dd142459aac66d4421f6c")
LETTERS = ("PP-OCRv6_small_rec_onnx", "b8f84f0b80c529de40b4fbb3544b84fa7233a513")
LINES_SHA256 = "193bab7a04fca699a6c82e6abb5b81bdb28177f0abd4062552b04908dafb19f8"
LETTERS_SHA256 = "5435fd747c9e0efe15a96d0b378d5bd157e9492ed8fd80edf08f30d02fa24634"
ALPHABET_SHA256 = "ab078671bb49f06228eadccd34f1bb501e157f7a047095ffb943ba81512c77d1"

# Weights and bias of the last layer of the reading model, one column per letter.
OUTPUT_LAYER = ("linear_8.w_0", "linear_8.b_0")

KEPT = (
    " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]_abcdefghijklmnopqrstuvwxyz{|}~"
    "§°²·«»–—‘’“”•€£½×"
    "ÀÁÂÄÆÇÈÉÊËÌÍÎÏÑÒÓÔÖØÙÚÛÜßàáâãäåæçèéêëìíîïñòóôõöøùúûüÿŒœ"
)

target = Path(__file__).parents[2] / "androidApp/src/androidMain/assets/ocr"


def download(model: tuple[str, str], name: str, sha256: str) -> bytes:
    repository, revision = model
    with urllib.request.urlopen(f"{SOURCE}/{repository}/resolve/{revision}/{name}") as answer:
        data = answer.read()
    if hashlib.sha256(data).hexdigest() != sha256:
        raise SystemExit(f"{repository}/{name} is not the file this was written for")
    return data


def alphabet(config: str) -> list[str]:
    """The letters of the model: 0 stands for none, and a space comes after the last one of the file."""
    letters = [""]
    for line in config[config.index("character_dict") :].splitlines()[1:]:
        item = re.match(r"^\s*- (.*)$", line)
        if not item:
            break
        letter = item[1]
        if letter == "''''":
            letter = "'"
        elif len(letter) >= 2 and letter[0] == letter[-1] and letter[0] in "'\"":
            letter = letter[1:-1].replace("\\\\", "\\")
        letters.append(letter)
    return [*letters, " "]


def keep_letters(model: onnx.ModelProto, letters: list[str]) -> str:
    kept = [0] + [i for i, letter in enumerate(letters) if len(letter) == 1 and letter in KEPT]
    for weights in model.graph.initializer:
        if weights.name in OUTPUT_LAYER:
            weights.CopyFrom(numpy_helper.from_array(numpy_helper.to_array(weights)[..., kept], weights.name))
    model.graph.output[0].type.tensor_type.shape.dim[-1].dim_value = len(kept)
    del model.graph.value_info[:]
    return "".join(letters[i] for i in kept[1:])


def halve(model: onnx.ModelProto) -> None:
    """Stores the weights in 16 bits and widens them when the model is loaded, so it still computes in 32."""
    widened = []
    for weights in model.graph.initializer:
        if weights.data_type == TensorProto.FLOAT and np.prod(weights.dims) > 64:
            name = weights.name
            half = numpy_helper.to_array(weights).astype(np.float16)
            weights.CopyFrom(numpy_helper.from_array(half, f"{name}.half"))
            widened.append(helper.make_node("Cast", [f"{name}.half"], [name], to=TensorProto.FLOAT))
    names = {node.output[0] for node in widened}
    inputs = [value for value in model.graph.input if value.name not in names]
    nodes = [*widened, *model.graph.node]
    del model.graph.input[:], model.graph.node[:]
    model.graph.input.extend(inputs)
    model.graph.node.extend(nodes)


def save(model: onnx.ModelProto, name: str) -> None:
    halve(model)
    onnx.checker.check_model(model)
    onnx.save(model, target / name)


target.mkdir(parents=True, exist_ok=True)
save(onnx.load_from_string(download(LINES, "inference.onnx", LINES_SHA256)), "lines.onnx")
letters_model = onnx.load_from_string(download(LETTERS, "inference.onnx", LETTERS_SHA256))
config = download(LETTERS, "inference.yml", ALPHABET_SHA256).decode()
known = keep_letters(letters_model, alphabet(config))
save(letters_model, "letters.onnx")
(target / "letters.txt").write_text(known.removesuffix(" ") + "\n")
