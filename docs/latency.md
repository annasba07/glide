# How fast is Glide?

**The target is under 100 ms at the 95th percentile for each local interaction.** Windows x64 met that budget in the run below. The hosted Intel Mac missed it. A vision model can take several seconds. Use Guide and a copy of your file when testing a new app.

## What you should expect

- An immediate heading acknowledges a task, approval or stop. Open **Run details** to compare the first UI response with the review or result. Permission dialogs, other applications and model calls can add time.
- Exact local commands skip the model. A named field edit checks the target and its previous value again before replacing it. Glide then reads back all requested fields. If the view changes you may have to review a fresh image or start over.
- **Verified** means Glide checked a specific requested state. **Input sent** means an input was dispatched. **Unverified response** means a model described an outcome Glide could not prove. Check the app before saving or moving on.
- The measurements start in an open app, at a programmatic button click. They exclude launch, physical input delivery, voice recording, transcription and the time a person spends deciding. They include the first trial. Timing budgets do not waive a permission or safety check.

## Windows

The [Windows x64 job](https://github.com/annasba07/glide/actions/runs/50144439366/job/154625197898) ran the Wails app and WebView2 in a disposable Windows session at [1e3c5bb](https://github.com/annasba07/glide/tree/1e3c5bb). Each row measures one user decision through the matching visible result estimate. Times are milliseconds. The last four rows use a separate process with standard Win32 controls.

| Interaction | Trials | p50 | p95 | Maximum |
| --- | ---: | ---: | ---: | ---: |
| One verified practice change | 30 | 46.8 | 48.1 | 48.1 |
| Three verified practice changes | 30 | 47.0 | 48.3 | 48.4 |
| Practice review ready | 90 | 31.1 | 32.9 | 46.7 |
| Approve a practice change | 30 | 46.8 | 48.3 | 50.6 |
| Decline | 30 | 31.0 | 32.6 | 32.9 |
| Stop during review | 30 | 31.4 | 32.8 | 33.0 |
| Show sharing consent | 20 | 31.1 | 31.8 | 32.5 |
| Show model wait status | 20 | 31.5 | 32.2 | 32.3 |
| Cancel a waiting model | 20 | 31.0 | 32.1 | 32.7 |
| Guide suggestion in another process | 30 | 31.5 | 32.3 | 32.3 |
| Start a form edit to consent | 30 | 31.0 | 32.9 | 33.6 |
| Consent to review | 30 | 47.1 | 62.7 | 62.8 |
| Approval to verified edit | 30 | 62.4 | 63.4 | 64.3 |

The first feedback after approving a real edit took 33.0 ms p95. Three redraws required an additional approval, with p95 62.7 ms to the new review. All 30 edits passed direct readback with `WM_GETTEXT`, including checks on both untouched neighbors. Guide left all three values unchanged. Summing the decision times is a different measure from timing any one interaction.

Results vary. An [earlier run](https://github.com/annasba07/glide/actions/runs/50143638979/job/154622322532) stopped on the fourth edit after another preview change. An [earlier Windows x64 test](https://github.com/annasba07/glide/actions/runs/50136622959/job/154597795931) saw a 111.4 ms practice approval. A [Windows ARM64 run](https://github.com/annasba07/glide/actions/runs/50136627087/job/154597813006) saw a 130.4 ms wait-status outlier. That runner exercised read-only suggestions. The write test requires a foreground fixture on x64.

## macOS

The [Intel Mac job](https://github.com/annasba07/glide/actions/runs/50144439366/job/154625197301) measured a 67 ms p95 for two idle frames. Review, approval and Stop reached 68, 85 and 68 ms p95 respectively. Decline reached 116 ms and sharing consent 124 ms. During practice, the test also inspected a seven-point strip across three checkboxes in its own window. It found all 60 expected transitions.

| Window image | Trials | p50 | p95 | Maximum | At least 100 ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| One change | 30 | 48.7 | 320.7 | 977.9 | 5 |
| Three changes | 30 | 60.9 | 277.2 | 1261.4 | 6 |

These are hosted VM measurements. The optional observer can add load. It uses [a deprecated Core Graphics function](https://developer.apple.com/documentation/coregraphics/cgwindowlistcreateimage) only for the test process's own practice window. The app uses [ScreenCaptureKit](https://developer.apple.com/documentation/screencapturekit) for a selected window. The [Apple Silicon cross-build](https://github.com/annasba07/glide/actions/runs/50142428952/job/154618049747) passed architecture and ad hoc signature checks on Intel. Apple Silicon latency and real-world Accessibility permissions remain unverified.

## Network-isolated Docker measurements

The Linux test used a fresh virtual display, Firefox ESR, Openbox and LibreOffice Calc under Docker in WSL, with four CPUs, 4 GiB of memory and a read-only root. The test receives a small set of binaries and assets over standard input. It has no host display, personal profile, Docker socket or external network access. The image build and Go dependency download require network access.

In the same Firefox test harness the v0.2.0 preview reached 500 ms p95 for one change and 1,424 ms for three (12 trials each). At 1e3c5bb the two-frame estimate was 35 ms p95 for both (100 trials each). The practice target now acknowledges a synchronous change immediately. Glide batches transient updates and reuses an identical first preview without resending the JPEG. Live targets retain their checks.

An independent X11 reader checked that all three boxes started clear and changed to the correct pattern. The first matching displayed pixels took **49.7 ms p95** for one change and **49.3 ms p95** for three. The maximum across all 200 was 56.7 ms. The pixel observer samples only the generated fixture. The browser test also exercised reviews, approvals, declines, stopping and cancellation against a deliberately blocked loopback endpoint. The server checks cancellation of all 20 HTTP requests. This measures responsiveness during a wait.

The [Calc integration](calc.md) completed 36 generated tables, 176 formula edits, 36 no-op reruns, 11 guard cases and a resume after interruption. Time to the first request for approval was 2.8 ms p95. Through formula and value verification it was 19.9 ms p95. These tests use the real Calc process and CLI with injected approval decisions. They exclude modal dialog rendering and human decision time.

## Unfamiliar apps and model limits

The [48 individual cases](sandbox-results.json) record synthetic requests, expected effects and independent scores from [7479891](https://github.com/annasba07/glide/tree/7479891). Each started on a fresh private desktop. The local model was Gemma 4 31B through Ollama. An external test relay forwarded only synthetic observations and model requests to that local service. Scripted approvals accepted proposals in disposable fixtures, including wrong ones. Never use automatic approvals on a working desktop.

| Environment | Reading | Single tasks | Complex workflows |
| --- | ---: | ---: | ---: |
| Mousepad, Writer, Calc, Thunar, GNOME Calculator and Galculator | 5/6 | 4/6 | 2/24 |
| Notepad++, WinMerge and 7-Zip under Wine | 3/3 | 0/3 | 0/6 |

These runs used the Go planner, validation, review and observation logic with test adapters for X11 and Linux accessibility. Wine used Windows enumeration and input with a test display adapter. Native Windows and macOS capture and accessibility behavior can differ. The model tests are separate from the repeatable offline Docker command below.

The grader checked the answer or the actual app state, including saved-file state where requested. A correct result with a missing save failed. No model report counted as proof. Across all 48 tasks 14 met the independent criteria. None of the 63 inputs was reported as independently verified by Glide. Partial changes occurred. Writer appended the right text but left a requested save incomplete. A calculator displayed 38 while the model reported 308. The model also confused price and quantity in a table. The same 36 Linux tasks on the preceding build reached 5/6, 2/6 and 1/24. Single attempts are noisy and provide no general success-rate guarantee.

The 103 Linux model requests took 710 ms at the median, 1,031 ms at p95 and 9,870 ms at worst. `modelMs` includes the local relay and response parsing. `providerMs` records Ollama's own reported duration. Both include cold loading when it occurred. More than one call may be needed per task.

## Repeat the measurements

From the repository root with Go, Bash and a Linux Docker engine installed, run the following.

```sh
go mod download
GLIDE_TRIALS=100 bash tools/verify/run.sh
```

For native tests use **Actions → Verify Glide → Run workflow** on a disposable runner. Select **Inspect Mac pixels** to sample the generated checklist on Intel and Apple Silicon. Select **Linux and both Windows builds** to include the cross-process form test on Windows x64. The hosted Windows write test accepts only the synthetic test parent's exact window class and process. The normal app contains no benchmark controls. No microphone or real desktop model endpoint is involved.

Each run reports click to first feedback, matching interface state and a conservative presentation estimate. The latter includes image decoding where relevant and two animation frames. A frame callback is a chance to present content. Only the independent window and X11 observers look at displayed pixels. Neither measures light from a physical panel. The nearest-rank p95 threshold is strictly below 100 ms per interaction. Slow samples are retained. A missing state, wrong result, incomplete sample set or budget miss fails verification.
