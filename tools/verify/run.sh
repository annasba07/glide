#!/usr/bin/env bash
# Build a Linux test binary and test only on a disposable virtual desktop.
set -euo pipefail
cd "$(dirname "$0")/../.."
image=${GLIDE_VERIFY_IMAGE:-glide-verify:local}
if [[ -z "${GLIDE_VERIFY_IMAGE:-}" ]]; then
  docker build -t "$image" - < tools/verify/Dockerfile
fi
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
case "$(docker image inspect --format '{{.Architecture}}' "$image")" in
  amd64) ;;
  arm64) export GOARCH=arm64 ;;
  *) echo "Unsupported container architecture" >&2; exit 2 ;;
esac
stage=output/verification
mkdir -p "$stage"
go build -trimpath -buildvcs=false -tags purego,production -o "$stage/glide" ./cmd/glide
go test -c -trimpath -buildvcs=false -tags purego,production -o "$stage/latency" ./internal/desktop
# Pass only the exact test inputs. Never mount a desktop socket, the repo,
# a parent directory, Docker's socket, a user profile or host credentials.
tar cf - cmd/glide-desktop/ui/{app.js,bridge.js,icons.svg,index.html,recorder.js,settings.js,sky.svg,style.css,voice.js,wing.svg} \
  internal/desktop/testdata/runtime.js \
  internal/desktop/testdata/latency.js tools/verify/calc.py tools/verify/pixels.py tools/libreoffice/Glide.py \
  -C "$stage" glide latency | docker run --rm -i --init --network=none --user=1000:1000 \
  --cap-drop=ALL --security-opt=no-new-privileges --read-only \
  --pids-limit=384 --cpus=4 --memory=4g --shm-size=256m \
  --tmpfs /run/user/1000:rw,nosuid,nodev,uid=1000,gid=1000,mode=0700,size=48m \
  --tmpfs /tmp:rw,nosuid,nodev,mode=1777,size=1024m \
  --tmpfs /home/bench:rw,nosuid,nodev,exec,uid=1000,gid=1000,size=1024m \
  -e GLIDE_TRIALS="${GLIDE_TRIALS:-50}" -e GLIDE_TEST_FIREFOX=1 -e GLIDE_TEST_PIXELS=1 -e GLIDE_CALC_SANDBOX=1 \
  -e DISPLAY=:77 -e XDG_RUNTIME_DIR=/run/user/1000 "$image" dbus-run-session -- bash -ec '
    cd /home/bench
    test "$(id -u)" = 1000
    test "$(ls /sys/class/net)" = lo
    test ! -S /var/run/docker.sock
    tar xf -
    cp glide tools/libreoffice/Glide.py tools/verify/
    Xvfb :77 -screen 0 1280x800x24 -nolisten tcp -noreset > /tmp/display.log 2>&1 &
    for n in {1..100}; do xdpyinfo &>/dev/null && break; sleep .05; done
    xdpyinfo >/dev/null
    openbox >/tmp/wm.log 2>&1 &
    for n in {1..100}; do xprop -root _NET_SUPPORTING_WM_CHECK | grep -q "window id" && break; sleep .05; done
    python3 -u tools/verify/calc.py
    cd internal/desktop
    ../../latency -test.v -test.run "^TestFeedbackLatency$" -test.timeout 5m
  '
