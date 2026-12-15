"""Run both implementations locally on a single synthetic packing-list image.

Use the Freefall revision in docs/performance.md. No desktop capture, input or
provider is involved. Pillow is only needed by the reference implementation.
"""

import argparse
import base64
import json
from pathlib import Path
import platform
import statistics
import subprocess
import sys
import tempfile
import time

import PIL
from PIL import Image, ImageOps

PIN = "d6441f0ec08c0d4b77a02e72ca30c2a4633e9010"
parser = argparse.ArgumentParser()
parser.add_argument("freefall", type=Path, help="path to a trusted checkout of Freefall")
args = parser.parse_args()
checkout = args.freefall.resolve()
revision = subprocess.check_output(["git", "-C", checkout, "rev-parse", "HEAD"], text=True).strip()
if revision != PIN:
    parser.error(f"expected Freefall {PIN}")
sys.path.insert(0, str(checkout / "src"))
from freefall.capture.gate import ChangeGate, encode_jpeg
from freefall.commands import parse_line
from freefall.instant import match, plan

with tempfile.TemporaryDirectory() as tmp:
    raw = Path(tmp) / "list.rgba"
    output = subprocess.check_output(["go", "run", "-tags", "purego,production", "./tools/bench", "-fixture", raw])
    glide = json.loads(output)
    size = (glide["width"], glide["height"])
    img = Image.frombytes("RGBA", size, raw.read_bytes()).convert("RGB")
other = img.copy()
inverse = ImageOps.invert(img)
quality = glide["quality"]


def measure(n, func):
    times = []
    for _ in range(1 + glide["trials"]):
        t = time.perf_counter_ns()
        for _ in range(n):
            func()
        times.append((time.perf_counter_ns() - t) // n)
    return statistics.median(times[1:])


def encode(frame=img):
    return base64.b64encode(encode_jpeg(frame, quality))


def scroll():
    return plan(match("scroll down", platform="windows"), *size)


def click():
    return parse_line("click 600 360", width=size[0], height=size[1])


gate = ChangeGate()
gate.check(img, 0)


def unchanged():
    return gate.check(other, 0.25)[0]


def mixed():
    gate = ChangeGate()
    if gate.check(img, 0)[0]:
        encode()
    for i in range(1, 8):
        if gate.check(other, i / 4)[0]:
            raise AssertionError("unexpected second frame")


def changing():
    gate = ChangeGate()
    for i in range(8):
        frame = img if i % 2 == 0 else inverse
        if not gate.check(frame, i / 4)[0]:
            raise AssertionError("missed change")
        encode(frame)


assert scroll() and click() and not unchanged()
reference = {
    "scroll_intent": measure(100000, scroll),
    "parse_click": measure(60000, click),
    "unchanged": measure(250, unchanged),
    "jpeg_base64": measure(24, encode),
    "one_new_seven_same": measure(18, mixed),
    "eight_changing": measure(4, changing),
}
results = {
    "glide": glide,
    "freefall": {
        "revision": revision, "python": platform.python_version(), "pillow": PIL.__version__,
        "encoded_size": len(encode()), "median_ns": reference,
    },
    "freefall_time_divided_by_glide_time": {
        name: round(value / glide["median_ns"][name], 2) for name, value in reference.items()
    },
}
print(json.dumps(results, indent=2))
