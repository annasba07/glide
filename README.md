# Glide

A small, MIT-licensed voice and screen assistant for Windows and macOS. Pick a window, type or dictate a task, and see the next action on a preview. Use Guide to keep control of every click. Switch to Review when you want Glide to carry out individual steps.

![Glide shows a proposed click on Camera in the offline Kyoto packing list](docs/glide.png)

Glide is an independent implementation inspired by [Freefall](https://github.com/walidboulanouar/freefall) and the idea behind Skydive. The desktop app and CLI share one Go engine. The app uses [Wails](https://v3.wails.io/) with the system webview, native window capture and native input. The UI is bundled HTML, CSS and JavaScript. No app server, Python runtime, npm build or model download is required to try it.

## Start here

Download the [v0.1.0 preview](https://github.com/annasba07/glide/releases/tag/v0.1.0) for your processor and extract the ZIP before starting the app. These development builds lack publisher signatures and Apple notarization. Follow your device's software policies. You can also [build from source](#build-from-source).

| Platform | Archive | App | CLI |
| --- | --- | --- | --- |
| Windows 10/11 x64 | [Glide-Windows-x64.zip](https://github.com/annasba07/glide/releases/download/v0.1.0/Glide-Windows-x64.zip) | `Glide.exe` | `glide-cli.exe` |
| Windows 11 ARM64 | [Glide-Windows-ARM64.zip](https://github.com/annasba07/glide/releases/download/v0.1.0/Glide-Windows-ARM64.zip) | `Glide.exe` | `glide-cli.exe` |
| macOS 14+ on Apple Silicon | [Glide-macOS-AppleSilicon.zip](https://github.com/annasba07/glide/releases/download/v0.1.0/Glide-macOS-AppleSilicon.zip) | `Glide.app` | `glide` |
| macOS 14+ on Intel | [Glide-macOS-Intel.zip](https://github.com/annasba07/glide/releases/download/v0.1.0/Glide-macOS-Intel.zip) | `Glide.app` | `glide` |

The [source archive](https://github.com/annasba07/glide/releases/download/v0.1.0/Glide-source.zip) includes the desktop app, CLI, tests and build tools. Compare the SHA-256 hash of your ZIP with [SHA256SUMS](https://github.com/annasba07/glide/releases/download/v0.1.0/SHA256SUMS) using `Get-FileHash` in PowerShell or `shasum -a 256` on macOS.

Windows needs [Microsoft Edge WebView2](https://developer.microsoft.com/microsoft-edge/webview2/). macOS uses WKWebView. No administrator access is required by Glide. On macOS, an OS prompt may appear when you list or capture real windows. Live control additionally checks Accessibility and Input Monitoring. Only voice recording needs microphone access.

1. Open Glide. Select **Pack my camera** and press **Run**. The local practice planner changes the checklist and checks the result. Try **What’s left to pack?** No desktop access or network connection is needed.
2. Use the mode menu beside the microphone to try **Review**. Choose **Pack everything**, inspect the highlighted step and approve or decline it. Reset the list with the circular arrow.
3. Click **Practice window** and pick a non-sensitive, visible window. Real windows start in **Guide**. Try **Scroll down** to preview a local action, or set up a vision model for open-ended requests.
4. For input, choose **Review** or **Assist**, read the access prompt and start a task. Keep the selected window available. Use **Stop** or hold **Esc** to interrupt control. Already delivered actions cannot be undone by stopping.

Use **Ctrl+Shift+Space** on Windows or **⌘⇧Space** on Mac to bring Glide forward when the shortcut is available. Use **Ctrl+,** or **⌘,** for settings. Enlarge a preview with the expand button. **Run details** shows captures, reused images, planner calls, actions and elapsed time.

## Choose how much to automate

| Mode | Behavior |
| --- | --- |
| Practice | Applies actions only to the in-memory checklist. |
| Guide | Returns an answer or marks the next step. Sends no input. |
| Review | Requests approval before each click, drag, scroll, key or text entry. |
| Assist | Allows scrolling and individual local page, zoom and tab shortcuts. Every step in a local sequence needs approval. |

A new frame must match the planned frame and window location immediately before dispatch. Each approval is single-use and expires after 60 seconds. A changed window, a repeated ineffective step, a lost target or a malformed response can stop a run. The default is ten planning rounds with a three-minute deadline. See [safety and privacy](SECURITY.md) before using live control.

### Local commands

Try `scroll up`, `scroll down`, `page down`, `previous tab`, `next tab`, `zoom in`, `zoom out`, `reset zoom`, `press enter` or `type Hello, Kyoto!`. These skip the vision model in every mode.

**Click by name** with `click Camera` in practice or `click "Search"` in an application. Glide looks up an exact, case-insensitive accessible control name on the device. No vision model is involved. Quote labels containing “and” or “then”. In Guide, inspect the highlighted position. In live modes, verify the proposed click before approving it. If a label is missing or ambiguous, Glide stops. To ask your vision model to locate a difficult target, use a request like `Find the search button`. macOS requires Accessibility access for label lookup.

**Combine up to five local commands** with `then`. Try `Click Camera then click Headphones` on a fresh practice list. On a real window you can try `Click Search then type "Kyoto"`. Glide resolves each label on a new observation. Guide shows just the first step. Review and Assist require separate approvals. The sequence stops if an intermediate step has no visible effect. Quote typed text when another step follows, as in `type "Kyoto" then press enter`. Unquoted `type` takes all remaining words literally.

For explicit coordinates use `/click 500 500`, `/drag 250 250 750 750` or `/scroll 500 500 -3`. The top left of the selected window is `0 0` and the bottom right is `1000 1000`. Positive scroll values go down. Slash commands stand alone. The source file `internal/agent/action.go` defines the command language and key list. There is no shell command.

### Vision models

Open **Settings → Vision**. For local use, run [Ollama](https://ollama.com/) with an installed image-capable model, select **Find models**, pick one and save. Discovery checks up to 48 installed entries on the selected loopback endpoint. To test a provider without exposing a real window, enable **Use this model in practice** and try **Pack my camera**. A model must support images, streaming and concise instruction following.

| Provider | Configuration |
| --- | --- |
| Ollama | `http://127.0.0.1:11434` and a local vision model name |
| OpenAI-compatible | API root including `/v1`, model and optional session key. For example, a local server at `http://127.0.0.1:1234/v1` |
| OpenAI | Vision model ID and session key or `OPENAI_API_KEY` |
| Anthropic | Vision model ID and session key or `ANTHROPIC_API_KEY` |
| Google Gemini | Compatible vision model ID and session key or `GEMINI_API_KEY` |
| OpenRouter | Provider/model ID and session key or `OPENROUTER_API_KEY` |

The app asks before sharing a task and window images with a model. Each planning round includes the current image and up to six recent actions. Providers may charge for requests. Start at 1280 px on the long edge. Try 896 px for lower latency or 1600–1920 px for small controls. Model accuracy depends on the provider, zoom level and task.

### Voice

**Settings → Voice** defaults to the installed system recognizer. Windows uses the local SAPI dictation engine. The Mac app checks for on-device speech recognition and requires it for this mode. If the installed language or device is unsupported, Glide returns an error. No cloud fallback is automatic.

For local Whisper, choose the Whisper server option. The default base URL is `http://127.0.0.1:8178/v1`. The server must accept a multipart WAV at `/audio/transcriptions`, model `whisper-1` and return a JSON `text` field. The optional OpenAI service uses `gpt-4o-mini-transcribe` and a session key or `OPENAI_API_KEY`.

Tap the microphone, speak for up to 20 seconds and tap again. **Ctrl+Shift+M** or **⌘⇧M** toggles recording while Glide is focused. After the first local recording, hold that shortcut to talk and release it to finish. Cloud transcription always asks before each recording. Edit the transcript before pressing Run. Escape discards an active recording. System dictation also works in the task field. Optional spoken replies require a local English voice exposed by the webview. No speech engine or model weights are bundled.

## CLI

Run these examples from the extracted directory. On Windows use `.\glide-cli.exe` in place of `./glide`. Replace `ID` with the exact ID printed by `windows` and `MODEL` with an installed model name.

```sh
./glide demo --task "Pack everything"
./glide demo --task "Click Camera then click Headphones"
./glide doctor
./glide models
./glide demo --model MODEL --task "Pack only the camera"
./glide windows
./glide run --window ID --task "scroll down"
./glide run --window ID --task "Describe this window" --model MODEL --share
./glide run --window ID --task "page down" --mode review --control
./glide run --window ID --voice-file request.wav --model MODEL --share
./glide run -h
```

A real model request requires `--share`. Live input requires `--control` with `--mode review` or `--mode assist`. Type `yes` at each review prompt. The CLI uses local Whisper for 16 kHz mono PCM16 WAV clips by default. On Windows, add `--voice system` to use installed speech recognition. For Mac system speech, use Glide.app. `--base` or `GLIDE_BASE_URL` sets a custom API root. For a compatible server, `GLIDE_API_KEY` is read only when the base matches `GLIDE_BASE_URL`. Keep API keys out of command history.

## Build from source

Use [Go](https://go.dev/dl/) 1.26 or later. Clone the repository with Git or extract the [source ZIP](https://github.com/annasba07/glide/releases/download/v0.1.0/Glide-source.zip). If you have already extracted the ZIP, open the `Glide` directory and start with `go mod download`. These commands work in PowerShell and a macOS shell.

```sh
git clone https://github.com/annasba07/glide.git
cd glide
go mod download
go run ./cmd/glide demo
go test -tags purego ./...
go run ./tools/package
```

The last command builds the desktop app, CLI, platform resources and ZIP for the host in `dist/`. On macOS it adds an ad-hoc development signature with `codesign`. Use `go run ./tools/package -all -source` to produce all four archives, source and `SHA256SUMS`. Cross-compiling a Mac app cannot validate native permissions or supply Apple notarization. To run the desktop app directly on a supported OS use `go run -tags purego ./cmd/glide-desktop`.

## Performance and scope

Glide captures on request. There is no idle screenshot loop. It compares downscaled pixels directly, encodes only needed frames, reuses the JPEG for the preview and model, and processes one streamed command at a time. On one synthetic 1200 × 720 test, eight observations with one new image took 1.65 ms in Glide and 7.49 ms in Freefall. Eight changing images took 8.02 ms and 13.73 ms. Single-image encoding was faster in Freefall. [Measurements and reproduction steps](docs/performance.md) explain the scope.

This version targets supervised tasks in one window. It uses short dictated requests and foreground input. Continuous listening, background control, app launching, cross-window workflows and MCP are outside this release. Screens with constant animation, protected content, custom GPU rendering, modal windows or changing focus may be unsuitable.

## License

Glide is released under the [MIT License](LICENSE). See [third-party notices](THIRD_PARTY_NOTICES.txt) for the Go runtime, fonts and dependencies. The Freefall checkout is used only by the optional comparison script. Source contributors can start with [CONTRIBUTING.md](CONTRIBUTING.md).
