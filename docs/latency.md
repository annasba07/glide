# How fast is Glide?

**Glide targets under 100 ms at the 95th percentile for each local interaction.** First responses were generally quick. Displaying a verified change took longer, particularly on nested Windows forms and some hosted Intel Macs. Individual clicks can take longer on all platforms. A vision model can take several seconds. Use Guide and a copy of your file when testing a new app.

The [release measurements](https://github.com/annasba07/glide/releases/download/v0.3.0/Glide-latency.json) list timings by processor, test and phase, with sample counts, maximums and links to the runs. The tables below track the changes during development.

## What you should expect

- A heading acknowledges a task, approval or stop. Open **Run details** to compare the first UI response with consent, each approval to the next review, and the result. Permission dialogs, other applications and model calls can add time.
- Exact local commands skip the model. A named field edit checks the target and its previous value again before replacing it. Glide then reads back all requested fields. If the view changes you may have to review a fresh image or start over.
- **Verified** means Glide checked a specific requested state. **Input sent** means an input was dispatched. **Unverified response** means a model described an outcome Glide could not prove. Check the app before saving or moving on.
- The interface measurements start in an open app, at a programmatic button click. They exclude launch, physical input delivery, voice recording, transcription and the time a person spends deciding. They include the first trial. Timing budgets do not waive a permission or safety check.

## Windows

**Edit sent** in Run details estimates when Glide could show that the native assignment returned. It does not establish that the value was accepted or stayed correct. In the release tests only, the test host first reads all three fixture fields through `WM_GETTEXT` before delivering that event. The `sent` metric therefore includes confirmation of all three values in the fixture. `sent-paint` adds two animation callbacks. Glide still captures the window, checks the requested group again and prepares the next approval or the final result. A third-party app can apply a change asynchronously or refuse it. The test does not measure when a human can read the text in a separate window.

In the [Windows x64 test](https://github.com/annasba07/glide/actions/runs/50160004284/job/154680065221) at [d6fb998](https://github.com/annasba07/glide/tree/d6fb998), all 90 native edits passed independent readback. Estimated display time stayed below 80 ms for each edit. One of the 540 total interactions crossed 100 ms. A three-change practice task took 219.6 ms. The slowest first response was 39.6 ms.

**What the columns mean.** Each time is in milliseconds, from a single click. Feedback estimates the first heading update. Result measures when the matching state was ready in the UI. Display adds image decoding when relevant and two animation callbacks. The user’s thinking time between decisions is excluded.

| Interaction | Trials | Feedback p95 | Result p95 | Display p50 | Display p95 | Display max |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| One practice change | 30 | 33.2 | 15.6 | 46.3 | 48.7 | 64.3 |
| Three practice changes | 30 | 32.3 | 18.7 | 46.6 | 48.5 | 219.6 |
| Practice review ready | 90 | 32.5 | 8.9 | 31.3 | 32.6 | 47.3 |
| Approve a practice change | 30 | 32.9 | 16.6 | 46.2 | 48.3 | 49.4 |
| Decline | 30 | 32.6 | 9.0 | 31.3 | 32.7 | 32.7 |
| Stop during review | 30 | 32.5 | 8.1 | 31.2 | 32.5 | 32.7 |
| Show sharing consent | 20 | 32.4 | 5.5 | 31.0 | 32.4 | 32.5 |
| Show model wait status | 20 | 32.6 | 7.5 | 31.6 | 32.6 | 33.0 |
| Cancel a waiting model | 20 | 32.0 | 4.9 | 30.9 | 32.0 | 32.8 |
| Show a field suggestion in Guide | 30 | 32.7 | 17.9 | 31.8 | 46.5 | 46.9 |
| Start a single edit to consent | 30 | 32.2 | 5.9 | 31.3 | 32.2 | 32.5 |
| Consent to review | 30 | 32.8 | 18.4 | 31.8 | 47.7 | 47.7 |
| Approval to a verified edit | 30 | 31.6 | 53.5 | 77.7 | 78.5 | 78.8 |
| Start a multi-field task to consent | 30 | 31.9 | 5.7 | 31.2 | 32.0 | 32.3 |
| Consent to first review | 30 | 32.8 | 19.2 | 31.8 | 47.6 | 47.8 |
| First approval to next review | 30 | 31.6 | 56.1 | 77.5 | 78.7 | 78.8 |
| Final approval to verified result | 30 | 35.0 | 56.6 | 77.8 | 78.9 | 79.2 |

The second process used standard Win32 controls. The test checks focus and reads three controls independently with `WM_GETTEXT` after every approval. Thirty tasks change one value. Another 30 change two values and skip an already correct field in between. The test checks the intermediate state before authorizing the second edit. Guide never changed a field.

The same job also checked nested Windows Forms controls in a second application. All 20 pairs completed. Comparing the slower decision from each pair, the engine reached 46.8 ms p95 and 110.3 ms maximum. This excludes WebView2. A [prior run using the general UI Automation path](https://github.com/annasba07/glide/actions/runs/50159058044/job/154676725452) took 377.0 ms p95 for the same task. The runners differ. Glide recognizes a limited set of standard controls and reads their accessibility properties directly. It checks all requested fields again after each approved assignment. The fixture compares the returned values and bounds with UI Automation. Custom controls can still take the slower path.

A separate WebView2 test checked the actual checkbox colors, including an unchanged control. The first matching pixels took **80.3 ms p95** for one change and **79.1 ms** for three. All 60 were seen within 94 ms. The observer asks Windows to redraw only the test app's client area. This adds work. [Windows ARM64](https://github.com/annasba07/glide/actions/runs/50159058044/job/154676724748) completed 330 interactions with a maximum p95 of 47.8 ms. This runner tested practice and read-only suggestions. It did not test live edits.

### Nested form results through WebView2

The nested test edits a second process with six Windows Forms text boxes inside a group. Three are eligible. The test checks a password field, a read-only field and a disabled field separately. It checks the three eligible values after every assignment. It also checks that the review window has regained focus.

| Windows x64 run | One edit p95 | Next review p95 | Last edit p95 | Slowest display estimate |
| --- | ---: | ---: | ---: | ---: |
| [First full UI test](https://github.com/annasba07/glide/actions/runs/50161109865/job/154684009297) | 126.0 | 125.6 | 125.9 | 126.2 |
| [Deliver the result before restoring focus](https://github.com/annasba07/glide/actions/runs/50162456982/job/154688814475) | 140.8 | 141.2 | 142.1 | 171.5 |
| [Check the whole group on activation](https://github.com/annasba07/glide/actions/runs/50163841306/job/154693665232) | 78.8 | 79.6 | 110.2 | 110.4 |
| [Repeat with the preview attached to the review](https://github.com/annasba07/glide/actions/runs/50164933803/job/154697517293) | 111.0 | 110.1 | 110.5 | 124.8 |

All 90 nested assignments passed readback in each run. All 90 display estimates exceeded 100 ms in each of the first two runs. The first run also stopped before the third standard Win32 edit when the initial preview did not settle. The next run allowed an additional short wait for the first image only. All 90 Win32 edits passed and the maximum estimate was 95.4 ms. The nested decision itself took 101 ms p95 before display in that run. The Windows runners differed in speed.

The third run combined two lookups into one. After confirming the pixels and activating the window, Glide checked every requested control together and read the field to edit last. All 90 nested results reached the interface in 92.2 ms or less, with 87 of 90 display estimates under 100 ms. One intermediate review and two final approvals went over. In the standard Win32 test all 90 edits were under 79 ms, though the first multi-field consent prompt took 188 ms. The same runner returned 400 consistent images after rejecting 11 inconsistent first draws on a static form.

The fourth run passed all 180 independent edit checks. All 90 standard Win32 display estimates were at most 80.5 ms. The nested form had 87 estimates over budget. For that form the highest first-feedback p95 was 34.2 ms and the highest result-ready p95 was 90.9 ms. The engine took 78 ms p95 per decision. The [Windows ARM64 repeat](https://github.com/annasba07/glide/actions/runs/50164933803/job/154697517994) met the budget across 330 interactions, with a 76.4 ms maximum display estimate.

In a [separate timing test](https://github.com/annasba07/glide/actions/runs/50166614768/job/154703404038), looking up the six accessible control names took 10.3 ms p95 sequentially, 7.9 ms with two workers, 7.6 ms with three and 7.9 ms with six. That runner took 126.4 ms p95 from approval to the next review on the nested form. Glide now uses up to three workers for name discovery and enumerates the controls again before reading any values. Writes remain sequential.

[Bounded discovery in the WebView test](https://github.com/annasba07/glide/actions/runs/50167505422/job/154706551290) still exceeded the target on the nested form. The final decision reached 171.6 ms p95 and 203.6 ms maximum through the display estimate. The standard form stayed below 95 ms. All 180 assignments passed independent readback. Faster metadata lookup alone cannot bound another application's drawing time.

### Earlier Windows failures

- One Win32 draw can omit a control's text. The [first version requiring matching images](https://github.com/annasba07/glide/actions/runs/50152506199/job/154653647106) took 124.7 ms p95 for an edit and 141.4 ms for the next review. A [repeat](https://github.com/annasba07/glide/actions/runs/50153396134/job/154656764292) stopped at edit 88.
- Glide now compares a fresh draw with the previous confirmed bitmap. A changed image requires two matching fresh draws. Switching focus while drawing could [interrupt a run](https://github.com/annasba07/glide/actions/runs/50157347120/job/154670722332). [Capturing the active window](https://github.com/annasba07/glide/actions/runs/50158133879/job/154673462152) sped up readback but changed the title bar before the next review.
- Local field tasks on supported forms now show the client area. Glide compares the title, outer bounds and client geometry separately. [That change alone](https://github.com/annasba07/glide/actions/runs/50159058044/job/154676725452) still took 110.3 ms p95 to finish a pair. Glide now restores review focus after checking the fields. Neither pointer nor keyboard actions can use the field-only view.

## macOS

The [Apple Silicon run](https://github.com/annasba07/glide/actions/runs/50158562583/job/154674981809) used the native arm64 app on macOS 15. After reducing large shadows, estimated display time reached 44 ms p95 for one practice change, 42 ms for three, 35 ms for a review, 40 ms for an approval and 43 ms for Stop. One review out of 300 total interactions took 110 ms. The independent observer saw all 60 changes. Displayed pixels took **66.6 ms p95** for one change and **44.8 ms** for three. The maximum was 87.7 ms.

Apple Silicon has also missed the target. An [earlier test](https://github.com/annasba07/glide/actions/runs/50150592319/job/154646963398) recorded a 111 ms p95 estimate for the sharing prompt and a 183.1 ms first pixel observation. A [discarded rendering experiment](https://github.com/annasba07/glide/actions/runs/50158217578/job/154673767822) failed to establish a baseline and yielded no valid timings.

**Intel Mac performance varied substantially between hosted machines.** In the [test with lighter shadows](https://github.com/annasba07/glide/actions/runs/50158562583/job/154674981305), estimates were 84 ms p95 for one and three changes, 70 ms for a review, 72 ms for approval and 68 ms for Stop. Four of 300 estimates exceeded the budget. The independent observer missed the p95 target for one change. These readings include every trial. Each row has 30 observations for one change and 30 for three. All times are in milliseconds.

| Intel Mac test | One p95 | Three p95 | Maximum | At least 100 ms |
| --- | ---: | ---: | ---: | ---: |
| [Before deferred drawing](https://github.com/annasba07/glide/actions/runs/50144439366/job/154625197301) | 320.7 | 277.2 | 1261.4 | 11/60 |
| [First run with deferred drawing](https://github.com/annasba07/glide/actions/runs/50148238691/job/154638593042) | 48.6 | 47.9 | 146.9 | 2/60 |
| [Repeat with a reference checkbox](https://github.com/annasba07/glide/actions/runs/50149384075/job/154642625111) | 116.6 | 210.9 | 1050.5 | 9/60 |
| [Timing the observer](https://github.com/annasba07/glide/actions/runs/50150592319/job/154646964232) | 102.8 | 76.4 | 399.4 | 2/60 |
| [Review shown after decode](https://github.com/annasba07/glide/actions/runs/50155931875/job/154665714695) | 52.4 | 70.0 | 254.6 | 2/60 |
| [Discarded layer experiment](https://github.com/annasba07/glide/actions/runs/50158217578/job/154673767223) | 136.1 | 168.4 | 260.3 | 7/60 |
| [Lighter shadows](https://github.com/annasba07/glide/actions/runs/50158562583/job/154674981305) | 107.0 | 83.1 | 435.5 | 3/60 |
| [Repeat with lighter shadows](https://github.com/annasba07/glide/actions/runs/50164939992/job/154697538283) | 43.5 | 42.8 | 71.5 | 0/60 |

In that last run, the Intel Mac still took 154 ms p95 to show the consent dialog and 101 ms p95 to display the model wait status. [Apple Silicon on the same commit](https://github.com/annasba07/glide/actions/runs/50164939992/job/154697538828) returned all 300 estimates within 98 ms. Its independent pixel observations were 41.5 ms and 35.6 ms at p95 and 69.2 ms maximum.

A [test without a full-window consent backdrop](https://github.com/annasba07/glide/actions/runs/50166614768/job/154703404580) measured 89 ms and 80 ms p95 for the consent and wait screens. In the same run one and three checklist changes took 267 ms and 217 ms p95. The longest estimate was 494 ms. Performance on these shared machines remains variable.

With the monotonic clock, [Intel on macOS 15](https://github.com/annasba07/glide/actions/runs/50167511003/job/154706567910) recorded 228.9 ms and 131.6 ms p95 on the two pixel tests. One read lasted 403.3 ms. The highest p95 for first response was 126 ms. The [Apple Silicon job](https://github.com/annasba07/glide/actions/runs/50167511003/job/154706568418) on the same commit recorded 74.1 ms and 71.4 ms p95 and one pixel observation at 101.6 ms. [A separate Intel test on macOS 26](https://github.com/annasba07/glide/actions/runs/50168031292/job/154708345097) omitted the independent observer. All 340 interface states were ready in 68 ms or less, but the approval display estimate still reached 155 ms p95. The OS and runner also differed.

Two idle animation frames often take 67 ms on the hosted Intel machines. In one run a review was ready in 11 ms and its display estimate was 224 ms. The independent observer itself took up to 210 ms for one read in the lighter-shadow run. It adds load and uses [a deprecated Core Graphics function](https://developer.apple.com/documentation/coregraphics/cgwindowlistcreateimage) on a seven-point strip of its own window. Glide uses [ScreenCaptureKit](https://developer.apple.com/documentation/screencapturekit) to capture a selected application. No native timing above covers real permission dialogs, speech or Accessibility edits in another Mac application.

## Network-isolated Docker measurements

The Linux test used a fresh virtual display, Firefox ESR, Openbox and LibreOffice Calc under Docker in WSL, with four CPUs, 4 GiB of memory and a read-only root. The test receives a small set of binaries and assets over standard input. It has no host display, personal profile, Docker socket or external network access. The image build and Go dependency download require network access.

In the same Firefox test harness the v0.2.0 preview reached 500 ms p95 for one change and 1,424 ms for three (12 trials each). At [4daf36e](https://github.com/annasba07/glide/tree/4daf36e), the two-frame estimates were 38 ms and 39 ms respectively (100 trials each). The practice target acknowledges synchronous changes immediately. Glide batches transient updates and can reference an identical first preview without resending the JPEG.

Glide now checks intermediate practice states against their complete drawing inputs. It renders the image when the UI or a model requests it. All 32 states matched the original renderer. On an Intel Core Ultra 9 285K running Go 1.27.5 in WSL, the median of four benchmark runs for three changes dropped from 4.34 ms to 2.07 ms. Allocation fell from about 11.2 MB to 3.9 MB per operation. This includes rendering and encoding the final response. It excludes the browser. Native window observations continue to compare the captured pixels.

An independent X11 reader checked the starting pattern, the correct changes and an unchanged checkmark. The first matching displayed pixels took **50.6 ms p95** for one change and **50.9 ms p95** for three. All 200 transitions were observed. One took 132.4 ms. An earlier test missed one transition when it used a fixed pause before resetting. The current test waits for a matching sample. It also tests reviews, approvals, declines, stopping and cancellation against a deliberately blocked loopback endpoint. The server checks cancellation of all 20 HTTP requests.

The [source archive repeat](https://github.com/annasba07/glide/tree/947d77b) recorded 51.1 ms and 51.3 ms p95 over another 200 changes. Two were at least 100 ms. The worst reading was 1,939 ms in a run where the observer went 1,891 ms between samples. The maximum two-frame estimate for that single-change test was 39 ms. The display time during a gap is uncertain. The first observed match is an upper bound and stays in the sample set.

A [later build](https://github.com/annasba07/glide/tree/cded9d1) added checks for a delayed decode and a removed preview. Both prevented approval. In a short 40-change run, one observation took 2,030 ms during a 1,984 ms gap. The 200-change repeat recorded all 200 within 53 ms, at 50.5 ms and 50.7 ms p95. The longest gap was 3.1 ms. All 860 estimates in that repeat were under 100 ms.

**Why the independent observer changed.** At [b85c1e2](https://github.com/annasba07/glide/tree/b85c1e2), the observer recorded one 1,994.8 ms transition during an apparent 1,962.8 ms gap. A diagnostic repeat saw the wall clock advance 1,968.7 ms while the monotonic clock advanced 2.243 ms between the same two samples. A clock correction can distort the older numbers. Those results remain above. We cannot reconstruct each old interval.

Starting at [3420c5c](https://github.com/annasba07/glide/tree/3420c5c), the observer measures from the end of a confirmed baseline read to the end of the first matching draw, using one monotonic clock. This upper bound includes delivery of the baseline to the browser before the click. Windows and macOS use the same protocol. The browser continues to time its own clicks independently. In the 360-change Docker test the one-change p95 was 51.7 ms and the three-change p95 was 52.4 ms. There was one miss at 115.2 ms. The longest sampling gap was 3.9 ms.

The microphone test substitutes a pending media request before clicking the microphone. The first trial starts at the local recording approval and later trials at a microphone click. The test times the **Starting…** message and **Discard**, then delivers a simulated late stream and verifies that Glide releases it and preserves the task text. No audio device or speech engine is involved.

The [Calc integration](calc.md) completed 36 generated tables, 176 formula edits, 36 no-op reruns, 11 guard cases and a resume after interruption. Time to the first request for approval was 3.4 ms p95. Through formula and value verification it was 17.8 ms p95. These tests use the real Calc process and CLI with injected approval decisions. They exclude modal dialog rendering and human decision time. A separate test used the real approval dialogs and read back 12, 24, 10 and a total of 46. The saved file did not change.

## Unfamiliar apps and model limits

The [48 individual cases](sandbox-results.json) record synthetic requests, expected effects and independent scores for [the first run](https://github.com/annasba07/glide/tree/7479891) and [a repeat](https://github.com/annasba07/glide/tree/726a8ac). The repeat corrected a five-pixel offset in the Linux adapter for text selections. Each started on a fresh private desktop. The local model was Gemma 4 31B through Ollama. An external test relay forwarded only synthetic observations and model requests to that local service. Scripted approvals accepted proposals in disposable fixtures, including wrong ones. Never use automatic approvals on a working desktop.

| Environment | Reading | Single tasks | Complex workflows, first / repeat |
| --- | ---: | ---: | ---: |
| Mousepad, Writer, Calc, Thunar, GNOME Calculator and Galculator | 5/6 | 4/6 | 2/24 and 3/24 |
| Notepad++, WinMerge and 7-Zip under Wine | 3/3 | 0/3 | 0/6 and 0/6 |

These runs used the Go planner, validation, review and observation logic with test adapters for X11 and Linux accessibility. Wine used Windows enumeration and input with a test display adapter. Native Windows and macOS capture and accessibility behavior can differ. The model tests are separate from the repeatable offline Docker command below.

The grader checked the answer or the actual app state, including saved-file state where requested. A correct result with a missing save failed. No model report counted as proof. The first run met the independent criteria on 14 of 48 tasks. The repeat met them on 15 of 48. The one additional success was appending a line in Mousepad. Glide reported none of the 63 inputs in the first run or 68 in the second as independently verified. Partial changes occurred. Writer appended the right text but left a requested save incomplete. A calculator displayed 38 while the model reported 308. The model also confused price and quantity in a table. The same 36 Linux tasks on the preceding build reached 5/6, 2/6 and 1/24. Single attempts are noisy and provide no general success-rate guarantee.

The first 103 Linux model requests took 710 ms at the median, 1,031 ms at p95 and 9,870 ms at worst. The 106 requests in the repeat took 797 ms, 1,799 ms and 9,665 ms respectively. `modelMs` includes the local relay and response parsing. `providerMs` records Ollama's own reported duration. Both include cold loading when it occurred. More than one call may be needed per task.

## Repeat the measurements

From the repository root with Go, Bash and a Linux Docker engine installed, run the following.

```sh
go mod download
GLIDE_TRIALS=100 bash tools/verify/run.sh
```

For native tests use **Actions → Verify Glide → Run workflow** on a disposable runner. Select **Inspect Mac pixels** to sample the generated checklist on Intel and Apple Silicon. Select **Linux and both Windows builds** to run all Windows checks, including both cross-process forms and the independent redraw test on Windows x64. Choose **Inspect Windows pixels** to run just the x64 job. The hosted Windows write tests verify the synthetic parent’s window or a dedicated Windows Forms child started by the test itself. The normal app contains no benchmark controls. No microphone or real desktop model endpoint is involved.

Each run reports click to first feedback, matching interface state and a conservative presentation estimate. The latter includes image decoding where relevant and two animation frames. A frame callback is a chance to present content. Only the independent window and X11 observers inspect actual image data. None measure light from a physical panel. The nearest-rank p95 threshold is strictly below 100 ms per interaction. Slow samples are retained. A missing state, wrong result, incomplete sample set or budget miss fails verification.
