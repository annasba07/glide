import {$, call, choice, errorText, icon, node, on, received, setupWindow} from "./bridge.js";
import {initSettings, openSettings, prefs} from "./settings.js";
import {record, speak, stopSpeech} from "./voice.js";

const modes = {
  play: ["Practice", "Run automatically inside the sample list.", "layers"],
  ask: ["Ask", "Answer a question about this window. No clicks or typing.", "search"],
  guide: ["Guide", "Show the next step without sending input.", "compass"],
  review: ["Review", "Ask before every click, key press and text entry.", "eye"],
  assist: ["Assist", "Allow direct scrolling and navigation shortcuts. Review every model action.", "bolt"]
};
const practice = "practice";
let target = {id: practice, title: "Practice window"};
let mode = "play";
let windows = [];
let busy = false, current = null, pending = null, voice = null;
let generation = 0, serial = 0, lastImage = 0, countdown, awaitUpdate;
const isPractice = () => target.id === practice;
const dialogs = () => document.querySelector("dialog[open]");
const image = $("screen");
const mic = $("mic");

for (const i of document.querySelectorAll("i[data-icon]")) i.replaceWith(icon(i.dataset.icon));
for (const b of document.querySelectorAll(".dismiss")) b.onclick = () => b.closest("dialog").close();
for (const d of document.querySelectorAll("dialog")) d.addEventListener("click", e => {
  if (e.target === d && !d.matches(":hover")) d.close();
});

function report(msg) {
  $("message").textContent = msg;
  $("message").hidden = !msg;
}
function updateControls() {
  const blocked = busy || !!voice;
  for (const name of ["settings","provider","target","mode","refresh","clear"]) $(name).disabled = blocked;
  for (const b of $("examples").children) b.disabled = blocked;
  $("run").disabled = blocked || !$("task").value.trim() || $("frame").hidden;
  $("run").hidden = !!current || !!voice;
  $("stop").hidden = !current && !voice?.sending;
  $("task").disabled = blocked;
  $("task").hidden = !!voice && !voice.sending;
  $("recording").hidden = !$("task").hidden;
  mic.disabled = busy || (!!voice && (!voice.read || voice.sending));
  const voiceChanged = mic.classList.contains("active") !== !!voice;
  mic.classList.toggle("active", !!voice);
  mic.title = !voice ? "Record a voice request" : voice.sending ? "Transcribing" :
    voice.read ? "Finish recording" : "Opening microphone";
  mic.setAttribute("aria-label", mic.title);
  if (voiceChanged) mic.replaceChildren(icon(voice ? "stop" : "mic"));
  $("zoom").disabled = $("frame").hidden;
  $("clear").hidden = $("activity").hidden || !!current;
}

function details() {
  const demo = isPractice();
  const configured = !demo || prefs.useModel;
  const label = configured && prefs.model ? prefs.model : demo ? "On device" : "Set up model";
  $("modelName").textContent = label;
  $("provider").title = configured ? label + " · Vision settings" : "Built-in practice planner";
  $("provider").firstElementChild.replaceWith(icon(!configured || prefs.kind === "ollama" ? "cpu" : "cloud"));
  $("mode").firstElementChild.textContent = modes[mode][0];
  $("hint").textContent = demo && mode === "play" ?
    (prefs.useModel ? "Try your vision model on the sample image. Glide asks before sharing your request." :
      "Try Glide on the packing list, or choose a window from your desktop.") : modes[mode][1];
  if (!demo && !prefs.model) $("hint").textContent += " Set up a model for visual tasks.";
  $("scope").lastElementChild.textContent = demo ?
    (prefs.useModel ? "Practice only · Vision model" : "Practice only · No desktop access") :
    (mode === "guide" || mode === "ask" ? "Window preview · No input" : "Single window · Hold Esc to stop");
  $("stage").classList.toggle("real", !demo);
  $("windowName").textContent = target.title;
  $("target").title = "Choose a window · " + target.title;
  $("refresh").title = demo ? "Reset practice list" : "Refresh window preview";
  $("refresh").setAttribute("aria-label", $("refresh").title);
  const requests = mode === "ask" ?
    (demo ? [["search", "What’s left to pack?"]] :
      [["search", "What’s in this window?"], ["list", "Summarize what’s visible."]]) : demo ?
    [["camera", "Pack my camera"], ["list", "Pack everything"], ["search", "What’s left to pack?"]] :
    [["cursor", "Scroll down"], ["search", "Click Search"], ["layers", "What’s in this window?"]];
  $("examples").replaceChildren();
  for (const [glyph, label] of requests) {
    const b = document.createElement("button");
    b.append(icon(glyph), node("span", label), icon("insert"));
    b.onclick = () => {
      $("task").value = label;
      $("task").focus();
      report("");
      updateControls();
    };
    $("examples").append(b);
  }
  updateControls();
}

function sizeFrame() {
  if (!image.naturalWidth) return;
  const fit = (frame, width, height) => {
    const scale = Math.min(width / image.naturalWidth, height / image.naturalHeight);
    frame.style.width = Math.max(1, Math.round(scale * image.naturalWidth)) + "px";
    frame.style.height = Math.max(1, Math.round(scale * image.naturalHeight)) + "px";
  };
  fit($("frame"), $("canvas").clientWidth, $("canvas").clientHeight);
  if ($("lightbox").open) fit($("largeFrame"), $("lightbox").clientWidth - 40, $("lightbox").clientHeight - 40);
}
new ResizeObserver(sizeFrame).observe($("canvas"));
let imageRevision = 0, reviewImage = null;
let previewID = "", previewSrc = "";
function visiblePreview() {
  return !$("frame").hidden && image.complete && image.naturalWidth &&
    image.getAttribute("src") === previewSrc ? previewID : "";
}
image.onload = sizeFrame;
window.addEventListener("resize", sizeFrame);
function magnify() {
  const large = $("largeFrame");
  large.replaceChildren(...[...$("frame").children].map(el => {
    const clone = el.cloneNode(true);
    clone.removeAttribute("id");
    return clone;
  }));
  sizeFrame();
}
$("zoom").onclick = () => {
  $("lightbox").showModal();
  magnify();
};
$("lightbox").onclose = () => $("largeFrame").replaceChildren();
function marker(action) {
  const pos = (element, x, y) => {
    element.hidden = x == null || y == null;
    if (!element.hidden) {
      element.style.left = (x / 10) + "%";
      element.style.top = (y / 10) + "%";
    }
  };
  if (!["click","double","drag","scroll","right"].includes(action?.op)) action = null;
  pos($("marker"), action?.x, action?.y);
  pos($("markerEnd"), action?.op === "drag" ? (action.x2 || 0) : null, action?.y2 || 0);
  if ($("lightbox").open) magnify();
}
function showFrame(frame) {
  if (!frame?.jpeg) {
    if (frame?.id && frame.id === visiblePreview()) {
      marker();
      return true;
    }
    // A reordered event or an invalid reference must never show a marker
    // or enable approval on top of the wrong image.
    previewID = previewSrc = "";
    imageRevision++;
    image.removeAttribute("src");
    $("frame").hidden = true;
    $("loading").hidden = false;
    $("loading").textContent = "Preview unavailable. Refresh before continuing.";
    return false;
  }
  const src = "data:image/jpeg;base64," + frame.jpeg;
  previewSrc = src;
  previewID = frame.id || "";
  // An identical, already decoded preview is common just before approval.
  // Assigning src again invalidates layout and schedules a new decode.
  if (image.getAttribute("src") !== src || !image.naturalWidth) {
    imageRevision++;
    image.src = src;
  }
  image.alt = target.title + " preview";
  $("loading").hidden = true;
  $("frame").hidden = false;
  marker();
  return true;
}

function clearActivity(clearText = true, syncControls = true) {
  if (clearText) $("task").value = "";
  $("suggestions").hidden = false;
  $("activity").hidden = true;
  $("steps").replaceChildren();
  $("timing").textContent = "";
  $("approval").hidden = $("summary").hidden = $("stats").hidden = true;
  $("stats").open = false;
  $("stats").ontoggle = null;
  $("stats").querySelector("dl").replaceChildren();
  $("heading").textContent = "New task";
  marker();
  report("");
  if (syncControls) updateControls();
}

async function preview(reset = false) {
  busy = true;
  // Keep the synthetic list in place until its reset arrives. Unloading
  // and reinserting it forces two full repaints and a visible flash.
  const clearFrame = () => {
    $("frame").hidden = true;
    imageRevision++;
    previewID = previewSrc = "";
    image.removeAttribute("src");
    $("loading").hidden = false;
  };
  if (!reset || !isPractice() || !visiblePreview()) clearFrame();
  $("loading").textContent = "Preparing preview…";
  clearActivity(false, reset);
  if (!reset) details();
  try {
    showFrame(await call("Preview", target.id, reset));
  } catch (e) {
    clearFrame();
    $("loading").textContent = errorText(e);
  } finally {
    busy = false;
    updateControls();
  }
}
$("refresh").onclick = () => preview(isPractice());

function selectWindow(w) {
  $("chooser").close();
  target = w;
  mode = isPractice() ? "play" : "guide";
  preview();
}
function filterWindows() {
  const q = $("filter").value.toLowerCase();
  const box = $("windows");
  box.replaceChildren();
  for (const w of windows) if (w.title.toLowerCase().includes(q)) {
    const b = choice("monitor", w.title, "", () => selectWindow(w), w.id === target.id);
    b.title = w.title;
    box.append(b);
  }
  if (!box.children.length) box.append(node("p", "No matching windows. Restore minimized windows and refresh."));
}
async function listWindows() {
  const ticket = ++generation;
  $("listAgain").disabled = $("filter").disabled = true;
  $("windows").textContent = "Looking for windows…";
  try {
    const result = await call("Windows");
    if (ticket !== generation) return;
    windows = result || [];
    filterWindows();
    $("filter").disabled = false;
    if ($("chooser").open) $("filter").focus();
  } catch(e) {
    $("windows").textContent = errorText(e);
  } finally {
    if (ticket === generation) $("listAgain").disabled = false;
  }
}
$("target").onclick = () => {
  $("filter").value = "";
  $("chooser").showModal();
  listWindows();
};
$("chooser").onclose = () => {
  ++generation;
  windows = [];
  $("windows").replaceChildren();
};
$("listAgain").onclick = listWindows;
$("filter").oninput = filterWindows;
$("practice").onclick = () => selectWindow({id: practice, title: "Practice window"});
$("mode").onclick = () => {
  const choices = $("modeChoices");
  choices.replaceChildren();
  for (const value of isPractice() ? ["play","ask","guide","review"] : ["ask","guide","review","assist"]) {
    const [label, hint, glyph] = modes[value];
    choices.append(choice(glyph, label, hint, () => {
      mode = value;
      $("modes").close();
      clearActivity(false);
      details();
    }, mode === value));
  }
  $("modes").showModal();
};

function confirmRequest(recipient, control, label, timing) {
  const box = $("consent");
  $("consentTitle").textContent = label === "Record" ? "Voice request" : "Review this run";
  $("recipient").textContent = recipient;
  $("recipient").hidden = !recipient;
  $("controlNotice").textContent = control;
  $("controlNotice").hidden = !control;
  $("allow").textContent = label;
  box.returnValue = "";
  return new Promise(resolve => {
    const closed = () => {
      if (box.open) return;
      box.removeEventListener("close", closed);
      $("allow").onclick = null;
      resolve(box.returnValue === "allow");
    };
    // close() changes the state synchronously. The close event may
    // otherwise wait an entire frame before starting the approved work.
    $("allow").onclick = event => {
      if (!box.open) return;
      if (timing) timing.accepted = inputTime(event);
      box.close("allow");
      closed();
    };
    box.addEventListener("close", closed);
    box.showModal();
    if (timing) timing.consent = afterPaint();
  });
}

function describe(a, label) {
  if (!a) return "";
  const pos = a.x + ", " + a.y;
  switch (a.op) {
    case "fill": return "Replace the entire value of " + JSON.stringify(a.field) + " with " + JSON.stringify(a.text);
    case "type": return "Type " + JSON.stringify(a.text);
    case "key": return guide(a);
    case "scroll": return "Scroll " + (a.amount > 0 ? "down " : "up ") + Math.abs(a.amount) + " at " + pos;
    case "drag": return "Drag from " + pos + " to " + (a.x2 || 0) + ", " + (a.y2 || 0);
    case "wait": return "Wait " + a.amount + " ms";
    case "double": return "Double-click at " + pos;
    case "right": return "Right-click at " + pos;
    case "click": return (label ? "Click “" + label + "” at " : "Click at ") + pos;
    default: return a.text;
  }
}
function review(e) {
  const changes = e.changes || [];
  const list = $("changes");
  list.replaceChildren();
  list.hidden = !changes.length;
  for (const [i, change] of changes.entries()) {
    const row = node("li", "");
    row.append(node("bdi", change.label), node("strong", change.on ? "On" : "Off"));
    if (!e.scope && i + 1 === e.index) row.setAttribute("aria-current", "step");
    list.append(row);
  }
  const title = $("approval").querySelector("strong");
  title.textContent = e.scope ? "Review all proposed changes" : changes.length ?
    "Review change " + e.index + " of " + changes.length : e.localSteps > 1 ?
      "Review action " + e.step + " of " + e.localSteps : "Review this action";
  if (e.stats.refreshes > (current.refreshes || 0)) {
    current.refreshes = e.stats.refreshes;
    title.textContent = "Preview changed. Review this action again.";
  }
  const source = {ocr:"On-device text recognition", accessibility:"Accessibility", switch:"Switch state", field:"Named text field · Glide will check the result"}[e.source];
  $("command").textContent = e.scope ?
    "Each click still needs your approval." + (e.continue ? " The planner will check for further steps." : "") :
    describe(e.action, e.label) + (source ? "\n" + source : "");
  $("approve").textContent = e.scope ? "Accept plan" : "Allow once";
}

function guide(action) {
  if (!action) return "";
  const pointer = {
    click: "Click the marked spot.",
    right: "Right-click the marked spot.",
    double: "Double-click the marked spot.",
    drag: "Drag from the solid marker to the dashed marker."
  };
  if (action.op in pointer) return pointer[action.op];
  if (action.op === "scroll") {
    const amount = Math.abs(action.amount);
    return "Scroll " + (action.amount > 0 ? "down " : "up ") + amount +
      (amount === 1 ? " notch" : " notches") + " at the marker.";
  }
  if (action.op === "key") {
    const mac = document.body.classList.contains("mac");
    if (mac && action.text === "mod+home") return "Press Command + Up.";
    if (mac && action.text === "mod+end") return "Press Command + Down.";
    const mod = mac ? "Command" : "Ctrl";
    const keys = action.text.split("+").map(k => k === "mod" ? mod :
      k === "plus" ? "+" : k === "minus" ? "−" : k[0].toUpperCase() + k.slice(1));
    return "Press " + keys.join(" + ") + ".";
  }
  return describe(action);
}
let scrolling = false;
function step(msg, wait) {
  const list = $("steps");
  const old = list.querySelector(".pending");
  if (old && wait && msg) {
    old.lastElementChild.textContent = msg;
    return;
  }
  if (old) old.remove();
  if (msg) {
    const li = document.createElement("li");
    if (wait) li.classList.add("pending");
    li.append(icon(wait ? "clock" : "check"), node("span", msg));
    list.append(li);
    // Several events can land in one frame. Never force a layout for each.
    if (!scrolling) {
      scrolling = true;
      requestAnimationFrame(() => {
        scrolling = false;
        list.scrollTop = list.scrollHeight;
      });
    }
  }
}

// A label or model lookup may have sent the image in an earlier event.
// Never allow a user to approve against an older or undecoded preview.
function matchesPreview(preview) {
  return preview && preview.challenge === pending && preview.frame === lastImage &&
    preview.revision === imageRevision && visiblePreview() === preview.id;
}
async function enableApproval(e) {
  const active = () => current?.id === e.id && pending === e.challenge;
  const preview = {challenge:e.challenge, frame:e.frameSequence, revision:imageRevision, id:previewID};
  reviewImage = null;
  try {
    if (!preview.frame || !preview.id || lastImage !== preview.frame) throw Error();
    await image.decode();
    // Firefox can resolve decode() just before the new image becomes
    // current. Wait only while this exact review is still pending.
    while (active() && !image.complete) await new Promise(requestAnimationFrame);
    if (!active()) return;
    if (!matchesPreview(preview)) throw Error();
    // Publish the decoded preview and its enabled approval in the same
    // rendering opportunity. No partial view can be approved during decode.
    sizeFrame();
    reviewImage = preview;
    $("approval").hidden = false;
    $("approve").disabled = false;
    $("approval").scrollIntoView({block:"nearest"});
    const t = current.timing;
    const review = afterPaint();
    t.review ??= review;
    if (t.decision) {
      // Close this measurement before the user starts thinking about
      // the new decision. A replacement preview is a separate review.
      t.intervals.push({...t.decision, end:review});
      t.decision = null;
    }
  } catch {
    if (active()) {
      report("The matching preview wasn’t available. Refresh and try again.");
      decide(false);
    }
  }
}

function applyUpdate(e) {
  if (e.id !== current?.id) return;
  if (e.focusToken) received(e.focusToken);
  if (e.image && e.sequence > lastImage) {
    lastImage = showFrame(e.image) ? e.sequence : 0;
  }
  if (e.sequence <= serial) return;
  serial = e.sequence;
  awaitUpdate?.();
  clearInterval(countdown);
  if (current.stopping) return;
  $("timing").textContent = duration(e.stats.elapsedMs);
  $("heading").textContent = "Working";
  switch (e.stage) {
    case "capture": step("Reading the selected window…", true); break;
    case "locating": step("Looking for a matching control…", true); break;
    case "refresh": marker(); step("Preview changed. Check the new image before approving again."); break;
    case "replan": marker(); step("Window changed. Previous approval discarded."); break;
    case "checking": step("Checking the proposed changes against your request…", true); break;
    case "verifying": step("Checking switch states…", true); break;
    case "interrupted":
    case "observed": marker(); step(""); break;
    case "planning": step(isPractice() && !prefs.useModel ? "Checking the list…" : "Waiting for the vision model…", true); break;
    case "approval":
      pending = e.challenge;
      $("heading").textContent = "Your approval";
      const expiry = Date.now() + 60_000;
      const updateExpiry = () => {
        const left = Math.max(0, Math.ceil((expiry - Date.now()) / 1000));
        $("timing").textContent = left + "s to decide";
      };
      updateExpiry();
      countdown = setInterval(updateExpiry, 500);
      marker(e.action);
      step("");
      review(e);
      $("approval").hidden = true;
      $("approve").disabled = true;
      $("decline").disabled = false;
      enableApproval(e);
      break;
    case "acting":
    case "waiting": marker(e.action); step(describe(e.action, e.label), true); break;
    case "applied":
      step(describe(e.action, e.label), false);
      if (e.source === "field") {
        $("heading").textContent = "Checking the edit";
        step("Checking field values…", true);
        const decision = current.timing.decision;
        if (decision?.name === "Last approval") decision.sent = afterPaint();
      }
      break;
    case "suggested":
      const change = e.changes?.[0];
      const hint = change ? "Turn “" + change.label + "” " + (change.on ? "on." : "off.") : guide(e.action);
      current.suggestion = hint + (e.localSteps > 1 || e.changes?.length > 1 ? " Guide previews only the first step." : "") +
        (e.source === "ocr" ? " Matched by on-device text recognition." :
          e.source === "vision" ? " This is a visual estimate. Verify the marked spot." : "");
      marker(e.action); step(""); break;
    case "answer":
    case "unverified":
    case "ask":
    case "done": marker(); step(""); break;
  }
}
on("update", applyUpdate);

async function decide(allow, event) {
  if (!pending || !current || (allow && $("approve").disabled)) return;
  if (allow && !matchesPreview(reviewImage)) {
    report("The preview changed. Refresh and try again.");
    allow = false;
  }
  reviewImage = null;
  const challenge = pending;
  const run = current;
  run.timing.decision = {name:allow ? "Last approval" : "Decline", start:inputTime(event)};
  pending = null;
  clearInterval(countdown);
  $("heading").textContent = allow ? "Rechecking" : "Declining";
  $("timing").textContent = "";
  step(allow ? "Checking the approved window…" : "Declining this action…", true);
  $("approval").hidden = true;
  try {
    if (!await call("Decide", run.id, challenge, allow) && current === run) report("This action expired. Run the task again.");
  } catch (e) { report(errorText(e)); }
}
// Never carry a press or double-click from one decision to another.
// Keyboard and assistive activations have a zero click count.
let pressedChallenge = null;
$("approve").onpointerdown = () => { pressedChallenge = pending; };
$("approve").onpointercancel = () => { pressedChallenge = null; };
$("approve").onclick = e => {
  const fresh = !e.detail || (e.detail === 1 && pressedChallenge === pending);
  pressedChallenge = null;
  if (fresh) decide(true, e);
};
$("approve").onkeydown = e => {
  if (e.repeat && (e.key === "Enter" || e.key === " ")) e.preventDefault();
};
$("decline").onclick = e => decide(false, e);
function duration(ms) {
  return ms >= 1000 ? (ms / 1000).toFixed(2) + " s" : ms === 0 ? "<1 ms" : ms + " ms";
}
function finish(result) {
  clearInterval(countdown);
  if (result.state !== "suggested") marker();
  const s = result.stats;
  $("heading").textContent = ({
    suggested:"Next step", stopped:"Stopped", done:"Verified", ask:"Your turn", error:"Paused",
    answer:"Answer", sent:"Input sent", unverified:"Unverified response"
  })[result.state] || "Task";
  step("");
  if (s) {
    $("timing").textContent = duration(s.elapsedMs);
    $("stats").hidden = false;
    const timing = current?.timing;
    if (timing) timing.result = previewPaint();
    // Most runs never open the details. Keep building the table and
    // formatting its measurements off the path to the visible result.
    $("stats").ontoggle = () => {
      if (!$("stats").open) return;
      $("stats").ontoggle = null;
      showStats(s, timing);
    };
  }
  const box = $("summary");
  box.hidden = false;
  box.className = result.state === "error" ? "error" : result.state === "done" ? "" : "info";
  if (result.state === "suggested" && current?.suggestion) box.textContent = current.suggestion;
  else if (result.state === "error") box.textContent = result.message[0].toUpperCase() + result.message.slice(1);
  else if (result.state === "unverified") box.textContent = "Check the window. Glide could not confirm this response.\n" + result.message;
  else box.textContent = result.message;
  if (prefs.readAloud && ["done","ask","answer"].includes(result.state)) {
    try { speak(result.message); } catch (e) { report(errorText(e)); }
  }
}

function showStats(s, timing) {
  const dl = $("stats").querySelector("dl");
  dl.replaceChildren();
  for (const [name,value] of [
    ["Window captures", s.captures], ["Identical captures reused", s.reused],
    ["Planner calls", s.requests], ["Actions applied", s.applied],
    ["Verified changes", s.verified], ["New approvals requested", s.refreshes], ["Stale previews replanned", s.replans],
    ["First proposal", duration(s.readyMs)], ["Waiting for approval", duration(s.approvalMs)],
    ["Verification reads", duration(s.verifyMs)], ["Capture time", s.captureMs + " ms"], ["Planner time", s.planMs + " ms"],
    ["Input time", s.dispatchMs + " ms"], ["Total including approval", s.elapsedMs + " ms"]
  ]) dl.append(node("dt",name), node("dd",value));
  if (!timing) return;
  const measure = (label, promise, start = timing.start) => {
    const row = node("dd", "Measuring…");
    dl.append(node("dt", label + "¹"), row);
    promise.then(end => {
      row.textContent = end == null ? "Unavailable" : duration(Math.round(Math.max(0, end - start)));
    });
  };
  measure("First UI response", timing.feedback);
  if (timing.consent) measure("Run to consent", timing.consent);
  if (timing.accepted != null) {
    if (timing.review) measure("Start task to review", timing.review, timing.accepted);
    else measure("Start task to result", timing.result, timing.accepted);
  } else if (timing.review) measure("Run to first review", timing.review);
  for (const [i, interval] of timing.intervals.entries()) {
    if (interval.sent) measure("Approval " + (i+1) + " to edit sent", interval.sent, interval.start);
    measure("Approval " + (i+1) + " to next review", interval.end, interval.start);
  }
  if (timing.decision?.sent) measure("Last approval to edit sent", timing.decision.sent, timing.decision.start);
  if (timing.decision) measure(timing.decision.name + " to result", timing.result, timing.decision.start);
  measure("Run to result", timing.result);
}

// Two animation callbacks bracket a paint opportunity. The UI never
// waits for this measurement to start the next operation.
function afterPaint() {
  return new Promise(resolve => requestAnimationFrame(() =>
    requestAnimationFrame(() => resolve(performance.now()))));
}
async function previewPaint() {
  const revision = imageRevision;
  try {
    await image.decode();
    const end = await afterPaint();
    return revision === imageRevision ? end : null;
  } catch { return null; }
}
function inputTime(event) {
  const now = performance.now();
  // Some webviews use an epoch-based event timestamp.
  return event?.timeStamp > 0 && event.timeStamp <= now ? event.timeStamp : now;
}
async function run(event) {
  if (busy || voice || $("run").disabled) return;
  const timing = {start:inputTime(event), feedback:afterPaint(), intervals:[]};
  const prior = $("heading").textContent;
  $("heading").textContent = "Checking request…";
  stopSpeech();
  const d = {
    id: crypto.getRandomValues(new Uint32Array(4)).join("-"),
    window: target.id, mode, task: $("task").value.trim(), previewID: visiblePreview(),
    useModel: prefs.useModel, steps: prefs.limit, edge: prefs.edge,
    provider: {kind:prefs.kind, model:prefs.model, base:prefs.base, key:prefs.key}
  };
  busy = true;
  report("");
  try {
    // Offline practice and Guide without a model cannot share data
    // or send OS input. Run still validates the route and consent in Go.
    const offline = (d.window === practice && !d.useModel) || (d.mode === "guide" && !d.provider.model);
    if (!offline) updateControls();
    const route = offline ?
      {destination:"", control:false} : await call("Check", d);
    d.destination = route.destination;
    d.allowControl = route.control;
    if (route.destination || route.control) {
      const notice = route.localSteps > 1 ? "Review each of the " + route.localSteps + " local commands before it runs." : modes[mode][1];
      const access = route.control ? notice + " Hold Escape to stop. Decline anything you don’t recognize." : "";
      const sharing = route.destination ? "Send the request and images of “" + target.title + "” to " +
        route.destination + " using " + prefs.model + "? The window may contain private data." : "";
      if (!await confirmRequest(sharing, access, "Start task", timing)) return;
    }
    clearActivity(false, false);
    current = {...d, timing};
    serial = lastImage = 0;
    $("activity").hidden = false;
    $("suggestions").hidden = true;
    $("heading").textContent = "Working";
    step("Reading the selected window…", true);
    updateControls();
    const result = await call("Run", d);
    for (const e of result.updates || []) applyUpdate(e);
    // The RPC and ordered event queue use separate transports. Do not drop
    // the last marker or preview when a short local task finishes first.
    if (serial < result.sequence) {
      await new Promise(resolve => {
        const timer = setTimeout(resolve, 350);
        awaitUpdate = () => {
          if (serial >= result.sequence) {
            clearTimeout(timer);
            resolve();
          }
        };
      });
      awaitUpdate = null;
      if (serial < result.sequence) report("Preview update delayed. Refresh before continuing.");
    }
    finish(result);
  } catch (e) {
    if (current) finish({state:"error", message:errorText(e)});
    else report(errorText(e));
  } finally {
    if (!current) $("heading").textContent = prior;
    current = pending = null;
    $("approval").hidden = true;
    busy = false;
    updateControls();
  }
}
$("run").onclick = run;
$("task").oninput = () => {
  if (!current && !$("activity").hidden) clearActivity(false);
  report("");
  updateControls();
};
$("task").onkeydown = e => {
  if (e.key === "Enter" && !e.isComposing) {
    e.preventDefault();
    run(e);
  }
};
$("clear").onclick = () => { clearActivity(); $("task").focus(); };

function discardVoice() {
  voice?.abort.abort();
  if (voice?.sending) call("Stop").catch(() => {});
  voice = null;
  $("heading").textContent = "New task";
  updateControls();
}
async function finishVoice() {
  const v = voice;
  if (!v?.read || v.sending) return;
  v.sending = true;
  updateControls();
  report("");
  $("heading").textContent = "Transcribing";
  try {
    const encoded = await v.read();
    if (voice !== v || v.abort.signal.aborted) return;
    const key = prefs.speechKey || (prefs.kind === "openai" ? prefs.key : "");
    const text = await call("Transcribe", {
      kind:prefs.speech, base:prefs.speechBase, key:prefs.speech === "openai" ? key : ""
    }, encoded);
    if (voice === v) $("task").value = text;
  } catch (e) {
    if (voice === v) report(errorText(e) + " Check Settings → Voice.");
  } finally {
    if (voice === v) {
      voice = null;
      $("heading").textContent = "New task";
      updateControls();
      $("task").focus();
    }
  }
}
let acceptedLocalMic;
async function startVoice(hotkey = false) {
  if (voice) return finishVoice();
  if (busy) return;
  const where = prefs.speech === "openai" ? "https://api.openai.com" :
    prefs.speech === "system" ? "system" : prefs.speechBase;
  if (prefs.speech === "openai" || acceptedLocalMic !== where) {
    const note = prefs.speech === "openai" ? "This sends audio to OpenAI." :
      prefs.speech === "system" ? "Glide uses the on-device recognizer. Review the transcript before running." :
      "A local Whisper transcription server must already be running. You can change it in Settings → Voice.";
    const question = where === "system" ? "Record up to 20 seconds for on-device transcription?" :
      "Record up to 20 seconds and send the clip to " + where + "?";
    if (!await confirmRequest(question, note, "Record")) return;
    // A permission dialog may consume the release. Use tap-to-toggle for
    // the first recording and for each explicitly authorized cloud clip.
    hotkey = false;
    if (prefs.speech !== "openai") acceptedLocalMic = where;
  }
  stopSpeech();
  clearActivity(false);
  const v = {abort:new AbortController(), heldSince:hotkey ? performance.now() : null};
  voice = v;
  $("heading").textContent = "Voice request";
  $("micState").textContent = "Starting…";
  $("seconds").textContent = "0:00";
  updateControls();
  try {
    v.read = await record(v.abort.signal, seconds => {
      if (voice === v) $("seconds").textContent = "0:" + String(seconds).padStart(2,"0");
    }, () => { if (voice === v) finishVoice(); });
    if (voice !== v) return;
    $("micState").textContent = "Listening";
    updateControls();
  } catch (e) {
    if (voice === v) {
      discardVoice();
      report(errorText(e));
    }
  }
}
mic.onclick = () => startVoice();
$("discard").onclick = discardVoice;
function stop(event) {
  if (voice) discardVoice();
  if (current && !current.stopping) {
    current.stopping = true;
    call("StopRun", current.id).catch(e => report(errorText(e)));
    current.timing.decision = {name:"Stop", start:inputTime(event)};
    clearInterval(countdown);
    $("heading").textContent = "Stopping…";
    $("timing").textContent = "";
    step("Cancelling the task…", true);
    $("approval").hidden = true;
    pending = null;
  }
  stopSpeech();
}
$("stop").onclick = stop;
window.addEventListener("keydown", e => {
  if (e.key === "Escape") {
    if (current || voice) {
      dialogs()?.close();
      stop(e);
    } else stopSpeech();
  }
  if (e.code === "KeyM" && e.shiftKey && (e.ctrlKey || e.metaKey) && !dialogs() && !e.repeat && !mic.disabled) {
    e.preventDefault();
    startVoice(true);
  }
  if (e.key === "," && (e.ctrlKey || e.metaKey) && !dialogs() && !busy && !voice) {
    e.preventDefault();
    openSettings();
  }
});
// A short shortcut tap keeps recording. A hold is push-to-talk. Never
// leave a hotkey recording open because another window received the keyup.
window.addEventListener("keyup", e => {
  if (!["KeyM","ShiftLeft","ShiftRight","ControlLeft","ControlRight","MetaLeft","MetaRight"].includes(e.code)) return;
  if (voice?.heldSince == null || voice.sending) return;
  const duration = performance.now() - voice.heldSince;
  voice.heldSince = null;
  if (duration < 300) return;
  if (voice.read) finishVoice();
  else {
    discardVoice();
    report("The microphone wasn’t ready. Try the shortcut again or tap the microphone.");
  }
});
window.addEventListener("blur", () => {
  if (voice?.heldSince != null && !voice.sending) discardVoice();
});
window.addEventListener("pagehide", stop);
on("summon", () => {
  if (!dialogs() && !busy && !voice) $("task").focus();
});
async function boot() {
  const info = await call("Info");
  setupWindow(info);
  initSettings(info, () => {
    clearActivity(false);
    details();
  });
  await preview();
}
boot().catch(e => $("loading").textContent = "Could not start Glide. " + errorText(e));
