"""Read the generated practice image on a private Xvfb display outside Firefox."""
import json
import os
import sys
import time

from Xlib import X, display


def sample(x, y, step):
    if (os.environ.get("GLIDE_TEST_PIXELS") != "1" or os.environ.get("DISPLAY") != ":77"
            or os.getuid() != 1000 or os.listdir("/sys/class/net") != ["lo"]):
        raise RuntimeError("use tools/verify/run.sh on the isolated test display")
    d = display.Display()
    root = d.screen().root
    geo = root.get_geometry()
    if not (4 <= x < geo.width - 4 and 5 <= y and 8 <= step and y + 3 * step + 5 < geo.height):
        raise ValueError("practice image out of view")
    try:
        while True:
            start = time.monotonic_ns() // 1000
            data = root.get_image(x - 3, y - 3, 7, 3 * step + 7, X.ZPixmap, 0xffffffff).data
            end = time.monotonic_ns() // 1000
            # The lab X server uses 24-bit RGB in 32-bit little-endian ZPixmap.
            def red(i):
                at = i * step * 7 * 4
                return sum(data[at + 2:at + 7 * 7 * 4:4]) // 49
            print(json.dumps({"Start": start, "End": end, "Red": [red(i) for i in range(4)]}))
            time.sleep(.002)
    finally:
        d.close()


if __name__ == "__main__":
    sample(*map(int, sys.argv[1:]))
