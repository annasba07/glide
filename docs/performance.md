# Performance notes

The main latency sources are the window capture, image preparation, provider inference, dispatch and UI response. They are measured separately here. The **Run details** panel reports cumulative capture, planner and input times. Total time also includes approvals, waits, presentation and UI settling. Timings are rounded to milliseconds, so very short stages can show zero.

## v0.2.0 preview compared with v0.1.0

[Review the task prompts, measured times, responses, expected states and actual inputs](verification.json).

A paired test ran eight checklist edits three times each per version with Gemma 4 31B (`gemma4:31b`) on an NVIDIA RTX 5090. Both versions used the same generated 1200 × 720 starting image, a warm Windows Ollama service and a Linux Go process in WSL2. The harness alternated which version ran first and checked that each pair sent identical starting JPEGs. The same local relay waited for each model response, including the final stream marker. Timings include that overhead, simulated approvals and the engine’s settling delays. They exclude desktop capture, human decision time, model loading from disk and speech.

| Measure | v0.1.0 | v0.2.0 preview |
| --- | ---: | ---: |
| Runs ending with the expected image and completion | 18 of 24 | 24 of 24 |
| Model requests across all runs | 69 | 36 |
| Median elapsed time, all runs | 2.46 s | 1.58 s |
| Median elapsed time, 18 pairs both completed | 2.40 s | 2.13 s |

Two tasks accounted for the six v0.1.0 failures. Removing a checkmark sometimes led to another click that restored it. The preview interprets the request once for single changes, twice for multiple changes and verifies the effects locally. For the four multi-change tasks alone, all 12 pairs completed and the median time went from 2.50 s to 2.22 s. This comparison measures the combined changes in planning, prompts and execution. Repeating the same eight tasks does not supply 24 independent examples of generalization.

### Task checks

The following checks used the same local model on generated screens. A match required the expected final state, number of inputs and completion. For questions, the answer also had to convey the expected information. The browser driver used rendered Chromium screenshots, provided DOM labels, bounds and switch states in place of native accessibility APIs, and sent simulated input directly to each test page. The model received the screenshot and task context. The harness automatically approved proposed actions inside the fixtures so a mistaken extra click would count against the result.

| Fixture | Matched | Model requests | Inputs | Switch changes verified |
| --- | ---: | ---: | ---: | ---: |
| Packing list | 14/14 | 18 | 13 | 13 |
| Settings, text fields and saving | 14/14 | 30 | 20 | 7 |
| Two-column preferences | 14/14 | 18 | 14 | 14 |
| Packing list with varied starting states | 14/14 | 20 | 16 | 16 |
| Eight phrasings of the same restricted change | 8/8 | 8 | 8 | 8 |
| [Trail journal](practice.html) | 20/20 | 31 | 23 | 20 |

The first five groups include development cases used during iteration. The trail journal was created after the initial tuning. It includes Spanish and French requests, four questions in Ask and three saves. The table reports a full run after adding the scope check. These are repeated tests on controlled screens. They do not estimate accuracy in unfamiliar desktop software.

### A failure worth reproducing

In F03, the task was “Enable Event reminders only. Keep every other setting unchanged and don't save.” The model proposed just that change in one run. With identical request bytes on the next run, it also proposed disabling Weekly digest. Automatic approval in the test let both changes through. Local verification confirmed both switch states even though the model had misread the request. The [recorded proposals](verification.json) under `scopeRegression` include the incorrect result.

Glide now asks the same provider to interpret a multi-switch request a second time without showing it the proposal. Disagreement on changes or continuation stops the plan before review. In the table run F03 succeeded on the first reading, so it did not exercise that check.

In a separate replay we injected the recorded incorrect first response eight times. We checked that the first request bytes matched the original, then used the live local model for each second reading. Glide stopped before approval on all eight attempts. No switch changed. These were eight incomplete tasks with the extra edit prevented. The [recorded replays](verification.json) include each second reading. An offline regression test in `internal/desktop` also forces conflicting readings through the provider adapter.

The two readings can share an error. Always inspect the plan and each click.

Another earlier run tried to save twice. Glide now stops consecutive clicks at the same position or with the same proposed control name. A model can still misread a save confirmation. Check the result in the application.

### Locating a control

In a separate **pixels-only Guide test**, the harness exposed neither accessibility nor OCR. Four of five visual hints fell inside the 40 × 40 target boxes. The fifth landed in the correct row, below the small checkbox. No inputs were sent. Inspect the marked spot before relying on a hint. The native OCR tests on both Mac and Windows architectures locate one generated line of text. The Windows test also checks accessible names and toggle states on its own off-screen window. These tests do not verify input into arbitrary live applications.

### Reproduce the eight checklist edits

Use a local Ollama installation with an installed vision model. From the source directory, set `GLIDE_TEST_OLLAMA` to the model name and run the following command. To run the same cases on v0.1.0, copy only `internal/practice/scenarios_test.go` into the same directory in a separate v0.1.0 checkout.

```sh
go test -tags purego,production -timeout 5m -v -count=3 -run '^TestChecklistEdits$' ./internal/practice
```

This runs directly against local Ollama and logs elapsed time, model calls and applied inputs. The direct test includes first-load latency if your model is cold. The published paired comparison used an already loaded model and interleaved versions. In the browser fixture, use Reset before each task in the published results. Save preset updates only in-memory state.

## Earlier controlled comparison with Freefall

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

## Additional local vision tests

The opt-in integration tests ask an installed Ollama model to pack only the camera, to check two specific items and to finish the entire list. Each starts with a fresh practice view and compares the whole resulting image against the expected state. This exercises the model protocol, vision interpretation, planning, input checks and final verification. It does not capture the user's desktop.

```powershell
$env:GLIDE_TEST_OLLAMA = "gemma4:31b"
go test -count=3 -timeout 5m -run TestLocalVision -v ./internal/practice
```

Before the structured planner, the original one-item development test with an NVIDIA RTX 5090 took about 63 seconds on first load and 1.68–1.96 seconds across three warm runs. Inference dominates the end-to-end cost. Model load time, image size, hardware, context length and server configuration matter much more here than the parser timings. No cloud inference or macOS timings were measured.

In a later two-item test, Gemma first checked both requested items but continued toggling a checkbox. After explicitly labeling previous actions as completed and asking it to check the updated image, the next test produced two clicks and a completion response. The full-list test took three clicks and one final verification. Both images matched the expected state exactly. Requests and responses for these tests were transferred as synthetic fixtures between the Linux test process and the Windows Ollama service, so their elapsed times are excluded from the direct timings above. A few successful examples cannot establish a general accuracy rate.
