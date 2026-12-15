# Performance notes

The main latency sources are the window capture, image preparation, provider inference, dispatch and UI response. They are measured separately here. The **Run details** panel reports cumulative capture, planner and input times. Total time also includes approvals, waits, presentation and UI settling. Timings are rounded to milliseconds, so very short stages can show zero.

## Controlled comparison

Both implementations read a synthetic 1200 × 720 packing list. Capture and provider latency are excluded. These are medians of nine timed trials after warm-up on an Intel Core Ultra 9 285K in Ubuntu 24.04 under WSL2, linux/amd64, Go 1.27.5 with production tags, Python 3.13.15 and Pillow 13.0.0. Reference code comes from [Freefall at d6441f0](https://github.com/walidboulanouar/freefall/tree/d6441f0ec08c0d4b77a02e72ca30c2a4633e9010). [Raw measurements](benchmark.json) are included.

| Operation | Glide | Freefall | Freefall time / Glide time |
| --- | ---: | ---: | ---: |
| One new observation and seven unchanged | 1.653 ms | 7.486 ms | 4.53× |
| Eight changing observations | 8.022 ms | 13.728 ms | 1.71× |
| One unchanged comparison | 0.087 ms | 0.823 ms | 9.47× |
| One JPEG and Base64 encoding | 1.018 ms | 0.818 ms | 0.80× |
| Recognize and resolve “scroll down” | 32 ns | 1,471 ns | 46× |
| Parse a center click | 47 ns | 2,546 ns | 54× |

The mostly static case uses two distinct pixel buffers with identical content. The reference gate sees timestamps from 0 to 1.75 seconds at 250 ms intervals. Both encode once, with JPEG quality 76. The changing case alternates the original image and its color inverse so both implementations accept and encode all eight. This stresses the encode path. It does not predict video or subtle animation behavior. Base64 sizes were 67,760 and 67,672 bytes respectively.

Glide tests exact equality of scaled RGBA buffers and geometry. Freefall uses its own change gate, which can ignore small changes and periodically refresh. Those semantics differ. Matching every rendered pixel helps reject stale actions but can stop more often on blinking cursors and animations. The parsers also differ in grammar, features and coordinate system. These figures cannot establish an overall application speedup. Freefall's Pillow encoder won the isolated JPEG test.

The direct command measurement includes the complete local parser. Recognizing both commands in `Click Camera then click Headphones` took 346 ns in Glide. Actual label lookup, action approval and dispatch are separate. The CLI applied that pair in a development run against the in-memory practice list in 225 ms, including six captures, three reused frames and zero planner calls. The desktop practice animation adds a deliberate 320 ms pause per step.

### Reproduce

From the Glide source root, the Go-only benchmark needs just Go. The optional comparison additionally needs Git, [uv](https://docs.astral.sh/uv/) and a trusted checkout of the pinned reference. Only the comparison script imports Python packages from that checkout. No provider, desktop access or model weights are needed.

```sh
go run -tags purego,production ./tools/bench
git clone https://github.com/walidboulanouar/freefall.git ../freefall-bench
git -C ../freefall-bench checkout --detach d6441f0ec08c0d4b77a02e72ca30c2a4633e9010
uv run --no-project --python 3.13 --with pillow==13.0.0 python tools/compare.py ../freefall-bench
go test -run '^$' -bench . -benchmem ./internal/agent ./internal/native
```

## Memory

The JPEG writer streams into the final Base64 string. On `BenchmarkEncode`, a uniform 1280 × 720 frame, this reduced the median allocated bytes per operation in three trials from 124,171 to 23,865. This measures Go allocations per encode. It excludes capture, the already allocated pixel array and the webview. Detailed images have larger compressed outputs.

Each native target retains the last published frame and can reuse one unpublished scratch buffer when consecutive renders are identical. The cache is limited to the window's lifetime. A changed frame becomes immutable before it is published. `BenchmarkStaticBitmap` isolates this allocation and comparison path, excluding the OS render.

The model loop also checks for repeated actions on a previously seen view. Three runs of `BenchmarkCycleCheck` on a repeated 1280 × 720 RGBA frame had a median time of 0.238 ms with zero allocations per repeated check. New entries add one small record per input to the run history. This check runs only for model inputs, outside the image preparation comparison.

## Voice processing

The recorder converts audio in small batches, retaining a single 640,044-byte WAV buffer for up to 20 seconds of 16 kHz mono PCM16. A 48 kHz recording previously retained up to 3,840,000 bytes of float samples and allocated another copy at the end. These figures exclude browser audio buffers, Base64, the native recognizer and IPC.

A development comparison on Windows with Node 24.19.0 used a generated 48 kHz sine wave in 2,048-sample batches. Across 21 trials after four warm-ups, the median time to finish a 20-second clip fell from 17.2 ms to 1.7 ms. Total conversion and Base64 work took 6.2 ms with the new encoder. This measures the fallback Base64 implementation and excludes speech recognition. The outputs matched byte for byte across 45 synthetic inputs at 15 sample rates. Run `node --test tools/voice.test.mjs` to check format, sample values, boundary handling, cutoff and cleanup.

## Native Windows capture

The opt-in Windows test creates an off-screen, non-activating two-tone window that belongs to the test process. It verifies geometry, orientation, downscaling, static frame equality and wrong-owner rejection. It sends no keystrokes or clicks. The following PowerShell commands require an interactive Windows desktop.

```powershell
$env:GLIDE_TEST_CAPTURE = "1"
go test -count=1 -run TestWindowsCapture -v ./internal/native
```

A 16-sample development measurement of a 1600 × 900 window downscaled to 1280 × 720 averaged 13.4 ms after combining color conversion and resizing. The earlier two-pass implementation averaged 30.6 ms on this machine. These measurements include native rendering and allocation. Other windows can have very different rendering costs.

## End-to-end local vision

The opt-in integration tests ask an installed Ollama model to pack only the camera, to check two specific items and to finish the entire list. Each starts with a fresh practice view and compares the whole resulting image against the expected state. This exercises the model protocol, vision interpretation, planning, input checks and final verification. It does not capture the user's desktop.

```powershell
$env:GLIDE_TEST_OLLAMA = "gemma4:31b"
go test -count=3 -timeout 5m -run TestLocalVision -v ./internal/practice
```

The original one-item development test with an NVIDIA RTX 5090 took about 63 seconds on first load and 1.68–1.96 seconds across three warm runs. Inference dominates the end-to-end cost. Model load time, image size, hardware, context length and server configuration matter much more here than the parser timings. No cloud inference or macOS timings were measured.

In a later two-item test, Gemma first checked both requested items but continued toggling a checkbox. After explicitly labeling previous actions as completed and asking it to check the updated image, the next test produced two clicks and a completion response. The full-list test took three clicks and one final verification. Both images matched the expected state exactly. Requests and responses for these tests were transferred as synthetic fixtures between the Linux test process and the Windows Ollama service, so their elapsed times are excluded from the direct timings above. A few successful examples cannot establish a general accuracy rate.
