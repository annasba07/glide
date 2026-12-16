# Safety and privacy

Glide is a supervised desktop assistant. Model output, transcripts and text inside a selected window can all be wrong. Review the actual target, proposed input and any resulting operation. A click or a short key sequence can publish, purchase, submit, delete or expose data. Keep sensitive apps, terminals, passwords, payment screens and administrative tools out of live runs.

## Data flow

- Practice opens with a generated checklist and built-in planner. Only an explicit model selection for practice shares the synthetic image. Your own task can still contain personal data.
- The window picker reads local window metadata. Choosing a window captures its preview locally, including any visible sensitive content in that window. The Windows backend requests the selected HWND. The macOS backend uses a single-window ScreenCaptureKit filter. Neither falls back to a desktop crop.
- Recognized local commands require no vision provider. A model task sends the task text, recent actions (which can contain typed text), the newest JPEG and an instruction prompt to the selected endpoint. A single authorization covers all planning rounds in that run. Ask and Guide can share images even though neither can dispatch input. Ask submits one observation. A follow-up request can include the label the model itself proposed and a signal that switch states were verified.
- Audio recording begins on request. The system speech option processes a finished clip with the installed recognizer. If you choose a transcription service, Glide sends audio to that endpoint when finished, including at the 20-second cutoff. The desktop returns the transcript for editing. The CLI processes a user-supplied WAV as its request. Optional read-aloud uses a voice marked local by the webview.
- Labeled targets and switch goals use UI Automation on Windows and Accessibility on macOS. Glide requests control metadata and on/off states. On macOS, it requests AXValue only after identifying a supported switch role. The selected app controls the metadata it reports. Before a live click the resolved target and the preview must still match.
- `find "Label"` and model label lookups can use local OCR on the captured pixels if an accessible label is absent. Exact matching can still identify an unrelated line. Ambiguity and known disabled or protected matches stop the lookup. OCR text, accessibility trees and native control IDs stay local. The provider can still see the same text in an authorized image.
- A local lookup or OCR call has a time limit and cannot send input. At most one native lookup can run at a time. A blocked OS call may outlive cancellation. The worker discards late results.
- The local Ollama and Whisper modes require a literal loopback address. A server listening on loopback may itself forward requests elsewhere. Verify the server, installed model and service settings. Provider requests ignore proxy environment variables, refuse redirects and require HTTPS outside loopback. A custom API URL is a trust decision.
- Session keys are held in memory. Preset environment keys are attached only to fixed service URLs. Model IDs, base URLs, mode-independent preferences and limits may persist in webview storage. Do not put secrets in these fields. Glide does not deliberately save task history, images, recordings or credentials to disk. The OS, webview, terminal history, provider and crash reporting infrastructure may retain data.
- Neither production executable runs a background HTTP listener. The optional developer preview runs on a loopback test server and is restricted to the practice list.

## Input boundaries

Real windows open in Guide. Control requires a separate selection and run-time consent. The desktop app waits for the matching preview to decode before enabling approval. Each approval has a single-use challenge that expires in one minute. Assist permits a single local scroll or direct navigation shortcut without action-by-action confirmation. It requires confirmation for every model-proposed input. Every step of a local sequence still needs approval, including scrolling. Actions completed before a declined step stay in effect. Do not enable Assist where scrolling or a shortcut could have unintended effects.

Before input Glide rechecks window identity, geometry and the captured downscaled pixels. The native backend brings the target forward if possible and checks focus and pointer coverage. Input uses OS keyboard and pointer events, so focus changes, timing, overlays, custom controls and key remapping can still redirect effects. A window ID can be reused by the OS. Pixel matching cannot detect a hidden state change or a difference lost during scaling. An action can open another application or affect resources beyond the selected window.

If a model proposes multiple switch changes in a live mode, Glide sends the same request and image to that provider again with a separate instruction. The second request omits the proposed goal and all local control metadata. The two readings must agree on actual changes and whether the task continues. A disagreement stops the plan before review. This check costs one additional request and can reject a correct plan. Both readings can make the same mistake.

Before allowing any input, inspect every proposed switch change and whether further planning will follow. The plan review authorizes no input. Each actual click requires separate consent. The executor compares the observed switch set with the expected state after each click. Controls outside that set, changes in other windows and external side effects are beyond this check. A failed verification stops further work and leaves earlier changes in place.

For stale pixels on a single model action, Glide may request one fresh proposal under the same sharing consent. The previous approval cannot transfer. Switch plans, changed window bounds and direct commands stop on stale previews. When a model cannot find a control, Guide alone may ask for a visual estimate. Visual markers can be inaccurate.

A per-run history of image hashes and model-proposed inputs stops repeated actions on a previously seen view, including clicks with small coordinate differences. This can miss loops on animated screens. The hashes only stop work. Glide still compares actual pixels before applying input.

Hold **Escape** during control or press **Stop** in Glide. In the CLI use **Ctrl+C**. Stopping cancels remaining work and requests. It cannot retract transmitted information, undo actions already sent, or guarantee an immediate response from another process. If a window changes after planning, check it before retrying. Avoid concurrent use of the mouse and keyboard during dispatch.

## Reporting issues

Share a minimal synthetic reproduction, OS and architecture, build version and expected result with the project maintainer through a private channel. Do not include real screenshots, window titles, API keys, transcripts or access tokens. Keep sensitive reports private until a fix is available.
