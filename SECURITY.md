# Safety and privacy

Glide is a supervised desktop assistant. Model output, transcripts and text inside a selected window can all be wrong. Review the actual target, proposed input and any resulting operation. A click or a short key sequence can publish, purchase, submit, delete or expose data. Keep sensitive apps, terminals, passwords, payment screens and administrative tools out of live runs.

## Data flow

- Practice opens with a generated checklist and built-in planner. Only an explicit model selection for practice shares the synthetic image. Your own task can still contain personal data.
- The window picker reads local window metadata. Choosing a window captures its preview locally, including any visible sensitive content in that window. The Windows backend requests the selected HWND. The macOS backend uses a single-window ScreenCaptureKit filter. Neither falls back to a desktop crop.
- Recognized local commands require no vision provider. A model task sends the task text, recent actions (which can contain typed text), the newest JPEG and an instruction prompt to the selected endpoint. A single authorization covers all planning rounds in that run. Guide can share images even though it cannot dispatch input.
- Audio recording begins on request. The system speech option processes a finished clip with the installed recognizer. If you choose a transcription service, Glide sends audio to that endpoint when finished, including at the 20-second cutoff. The desktop returns the transcript for editing. The CLI processes a user-supplied WAV as its request. Optional read-aloud uses a voice marked local by the webview.
- Click-by-name requests inspect local accessibility metadata inside the selected window. Matching uses UI Automation on Windows and Accessibility on macOS. This path does not request text-field values or share a control tree with a provider. Before a live click, the resolved point and the pixels must still match. An app controls the labels and geometry it reports, so verify the preview.
- The local Ollama and Whisper modes require a literal loopback address. A server listening on loopback may itself forward requests elsewhere. Verify the server, installed model and service settings. Provider requests ignore proxy environment variables, refuse redirects and require HTTPS outside loopback. A custom API URL is a trust decision.
- Session keys are held in memory. Preset environment keys are attached only to fixed service URLs. Model IDs, base URLs, mode-independent preferences and limits may persist in webview storage. Do not put secrets in these fields. Glide does not deliberately save task history, images, recordings or credentials to disk. The OS, webview, terminal history, provider and crash reporting infrastructure may retain data.
- Neither production executable runs a background HTTP listener. The optional developer preview runs on a loopback test server and is restricted to the practice list.

## Input boundaries

Real windows open in Guide. Control requires a separate selection and run-time consent. The desktop app waits for the matching preview to decode before enabling approval. Each approval has a single-use challenge that expires in one minute. Assist permits model-proposed scrolling and individual direct navigation shortcuts without action-by-action confirmation. Every step of a local sequence still needs approval, including scrolling. Actions completed before a declined step stay in effect. Do not enable Assist where scrolling or a shortcut could have unintended effects.

Before input Glide rechecks window identity, geometry and the captured downscaled pixels. The native backend brings the target forward if possible and checks focus and pointer coverage. Input uses OS keyboard and pointer events, so focus changes, timing, overlays, custom controls and key remapping can still redirect effects. A window ID can be reused by the OS. Pixel matching cannot detect a hidden state change or a difference lost during scaling. An action can open another application or affect resources beyond the selected window.

A per-run history of image hashes and model-proposed inputs stops repeated actions on a previously seen view, including clicks with small coordinate differences. This can miss loops on animated screens. The hashes only stop work. Glide still compares actual pixels before applying input.

Hold **Escape** during control or press **Stop** in Glide. In the CLI use **Ctrl+C**. Stopping cancels remaining work and requests. It cannot retract transmitted information, undo actions already sent, or guarantee an immediate response from another process. If a window changes after planning, check it before retrying. Avoid concurrent use of the mouse and keyboard during dispatch.

## Reporting issues

Share a minimal synthetic reproduction, OS and architecture, build version and expected result with the project maintainer through a private channel. Do not include real screenshots, window titles, API keys, transcripts or access tokens. Keep sensitive reports private until a fix is available.
