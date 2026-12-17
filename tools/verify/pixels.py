"""Observe the practice image on a private Xvfb display, outside Firefox."""
import bisect
import json
import os
import subprocess
import threading
import time

from Xlib import X, display


def now():
    return time.time_ns() / 1_000_000


def sample(coords, frames, stop):
    # Only a single seven-pixel strip across three known test checkboxes.
    # Keep timestamps and channel means in memory. No images leave Xvfb.
    d = display.Display()
    root = d.screen().root
    geo = root.get_geometry()
    x, y, step = coords
    if not (4 <= x < geo.width - 4 and 5 <= y and 8 <= step and y + 3 * step + 5 < geo.height):
        raise ValueError("practice image out of view")
    try:
        while not stop.is_set():
            start = now()
            data = root.get_image(x - 3, y - 3, 7, 3 * step + 7, X.ZPixmap, 0xffffffff).data
            end = now()
            # The lab X server uses 24-bit RGB in 32-bit little-endian ZPixmap.
            def red(i):
                at = i * step * 7 * 4
                return sum(data[at + 2:at + 7 * 7 * 4:4]) / 49
            frames.append((start, end, (red(0), red(1), red(3))))
            stop.wait(.002)
    finally:
        d.close()


def verify(frames, rows):
    times = [f[0] for f in frames]
    timings = {"one": [], "three": []}
    for row in rows:
        if row["Case"] not in timings:
            continue
        at = row["Epoch"]
        i = bisect.bisect_left(times, at)
        before = frames[max(0, i - 10):i]
        if not any(at - 25 <= start and end <= at and min(channels) > 195 for start, end, channels in before):
            raise RuntimeError("missing unchecked baseline for a trial")
        target = (False, True, False) if row["Case"] == "one" else (True, True, True)
        for j in range(i, len(frames)):
            start, end, channels = frames[j]
            if start >= at + row["Paint"] + 80:
                break
            if all(c < 150 if on else c > 195 for c, on in zip(channels, target)):
                timings[row["Case"]].append(end - at)
                break
        else:
            raise RuntimeError("pixel sampling stopped too early")
    ok = True
    for name, values in timings.items():
        n = len(values)
        if n != int(os.environ["GLIDE_TRIALS"]):
            raise RuntimeError(f"missing displayed results for {name}, observed {n}")
        values.sort()
        median, p95, p99, maximum = (values[(n * rank - 1) // 100] for rank in (50, 95, 99, 100))
        misses = sum(v >= 100 for v in values)
        print(f"Xvfb {name} n={n} p50={median:.1f} p95={p95:.1f} p99={p99:.1f} "
              f"max={maximum:.1f} ms misses={misses}")
        if median <= 0 or p95 >= 100:
            ok = False
    if not ok:
        raise RuntimeError("displayed result missed the 100 ms p95 budget")


def main():
    if (os.environ.get("GLIDE_TEST_PIXELS") != "1" or os.environ.get("DISPLAY") != ":77"
            or os.getuid() != 1000 or os.listdir("/sys/class/net") != ["lo"]):
        raise RuntimeError("use tools/verify/run.sh on the isolated test display")
    stop = threading.Event()
    frames, rows, worker = [], [], None
    with subprocess.Popen(["../../latency", "-test.v", "-test.run", "^TestFeedbackLatency$",
                           "-test.timeout", "5m"], stdout=subprocess.PIPE, text=True) as proc:
        try:
            for line in proc.stdout:
                if line.startswith("GLIDE_PROBE "):
                    if worker is not None:
                        raise RuntimeError("unexpected probe")
                    coords = tuple(map(int, line.split()[1:]))
                    worker = threading.Thread(target=sample, args=(coords, frames, stop))
                    worker.start()
                elif line.startswith("[{"):
                    rows = json.loads(line)
                else:
                    print(line.rstrip())
        finally:
            stop.set()
            if worker:
                worker.join()
    if rows:
        verify(frames, rows)
    if proc.returncode or not rows:
        raise RuntimeError("Firefox measurement failed")


if __name__ == "__main__":
    main()
