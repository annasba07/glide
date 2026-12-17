# Contributing to Glide

## Architecture

The CLI and desktop UI call the same bounded task runner. A run owns one target and one cancellation context. Captures are immutable. Approval, a fresh observation, native target checks and dispatch happen in order. Practice exercises the same interfaces without an OS handle.

| Path | Responsibility |
| --- | --- |
| `cmd/glide` | CLI, explicit sharing and control flags, approvals and cancellation |
| `cmd/glide-desktop` | Wails startup, platform chrome, shortcut and bundled UI |
| `internal/agent` | Commands, proposal validation, switch plans, approval, observation and verification |
| `internal/buildinfo` | Shared desktop, CLI and package version |
| `internal/desktop` | Desktop requests, destination checks, event sequence and single-use challenges |
| `internal/dictation` | WAV validation, metadata removal, Windows SAPI and macOS on-device Speech |
| `internal/model` | Structured model requests, stream parsing, speech HTTP and local model discovery |
| `internal/native` | Per-window capture, accessibility, on-device OCR, coordinate checks and input |
| `internal/wincom` | Small Windows COM wrapper for speech and control lookup |
| `internal/practice` | Offline list state, rendering and built-in planner |
| `tools` | Benchmarks, audio tests and release packaging |

Go supports one codebase for the UI bridge, streaming, concurrency, cancellation, CLI and native calls. Go modules pin the runtime dependencies. The image encoder has optimized CPU paths. Windows uses Win32 directly and macOS uses purego. The macOS build uses the `purego` tag and release builds disable cgo. Keep machine-specific code behind platform files. Use measurements before adding runtime dependencies or a second implementation language.

### Execution rules

Keep permission checks in Go. A model proposes a single operation or a set of switch states. Reject malformed responses, extra fields, unfinished streams and unknown operations. Keep accessibility records, OCR text and local control IDs out of provider messages.

For multi-switch changes, compare the intended effects of two readings of the same request. An agreement only permits review. Bind each actual input to a fresh approval. Before dispatch, recheck the resolved control, window identity, bounds and pixels. Re-read the full observed switch set after each click. Treat any unexpected change as a reason to stop. Keep a model's completion message distinct from locally verified state.

The tests `TestScopeDisagreementThroughProvider`, `TestPlanApprovalNeverApprovesAClick`, `TestVerifiedPlanAndEffectBoundary` and `TestVisualFallbackIsGuideOnly` exercise these boundaries without controlling a desktop. See [the practice fixture](docs/practice.html) and [measured limitations](docs/performance.md) for examples.

## Local checks

From a source checkout with Go 1.26+ and Node 22.13+ for the optional recorder tests, run the following.

```sh
go mod download
go mod verify
go vet -tags purego,production ./...
go test -timeout 2m -count=1 -tags purego,production ./...
node --test tools/voice.test.mjs
go run ./cmd/glide demo --task "Click Camera"
go run ./tools/package -all -source
```

The [latency report](docs/latency.md) explains the network-isolated Docker checks and native timing workflow. Use a disposable graphical runner for real window tests. The [earlier performance guide](docs/performance.md) includes optional native capture and local vision integration tests. On Linux or another race-enabled host with a C compiler, also run the following.

```sh
go test -race -cover -timeout 3m ./...
go test -fuzz=FuzzParse -fuzztime=30s ./internal/agent
go test -fuzz=FuzzProposal -fuzztime=30s ./internal/agent
go test -fuzz=FuzzLocalCommands -fuzztime=30s ./internal/agent
go test -fuzz=FuzzCommandStream -fuzztime=30s ./internal/model
go test -fuzz=FuzzWave -fuzztime=30s ./internal/dictation
```

For a Windows speech check, set `GLIDE_TEST_SPEECH_WAV` to the absolute path of a synthetic 16 kHz mono PCM16 WAV and run `go test -v -count=1 -run TestInstalledRecognizer ./internal/dictation`. The opt-in test prints the transcript. The CLI also accepts `demo --voice system --voice-file example.wav` on Windows.

For manual browser testing, set `GLIDE_UI_PREVIEW=1` and run `go test -v -count=1 -timeout 22m -run TestPreview ./internal/desktop`. Open the printed loopback URL. The harness serves the embedded UI's source directory and replaces the Wails bridge with an isolated practice transport. It permits no OS target, provider call or transcription. The browser itself can still prompt for recording if you select the microphone. The server exits after 20 minutes or when interrupted.

A manually triggered workflow in `.github/workflows/ci.yml` runs tests on Windows, Mac and Linux and packages the desktop host builds. Publishing a release, production signing and notarization are separate maintainer decisions. After changing Go dependencies, run `go mod tidy`, `go mod download` and `go run ./tools/package -notices`. Review the generated notices for nested licenses.

## Before a release

- Verify that a clean source archive builds. Check the ZIP checksums, CPU architecture, icon, version and executable flags.
- Use a disposable test window with no personal content. Verify Guide, an approved click, a rejected action, Escape and the stale-window guard. Check a scaled or secondary display.
- Check initial launch with permissions denied. Test voice only with an approved test device. Validate the local-only path independently of cloud integrations.
- Test non-ASCII text and changes in focus. Avoid typing data for a test into a real account, terminal or production document.
- Use a synthetic checklist or a mocked HTTP provider in automated tests. Keep recordings, tokens, real screenshots and OS window lists out of the repository.
