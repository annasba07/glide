import {$, call, node, errorText} from "./bridge.js";

const defaultBase = "http://127.0.0.1:11434";
const whisper = "http://127.0.0.1:8178/v1";
const store = "glide.settings.v1";
const defaults = {
  kind: "ollama", base: defaultBase, model: "", edge: 1280, limit: 10,
  useModel: false, speech: "system", speechBase: whisper, readAloud: false
};
let saved;
try { saved = JSON.parse(localStorage.getItem(store)); } catch {}
export let prefs = {...defaults, ...saved, key: "", speechKey: ""};
let info, changed, discovery = 0;
const err = text => {
  $("prefsError").textContent = text;
  $("prefsError").hidden = !text;
};
const placeholder = kind => info.keys[kind] ? "Using environment key" : "Enter a key";

function tab(voice) {
  $("voicePrefs").hidden = !voice;
  $("visionPrefs").hidden = voice;
  $("modelTab").classList.toggle("selected", !voice);
  $("voiceTab").classList.toggle("selected", voice);
  err("");
}

function providerChanged() {
  const kind = $("kind").value;
  const same = prefs.kind === kind;
  const local = kind === "ollama";
  const compatible = kind === "compatible";
  ++discovery;
  $("found").hidden = true;
  $("modelOptions").replaceChildren();
  $("discover").hidden = !local;
  $("discover").disabled = false;
  $("discover").textContent = "Find models";
  $("baseGroup").hidden = !local && !compatible;
  $("keyGroup").hidden = local;
  $("base").value = same ? prefs.base : (local ? defaultBase : compatible ? "http://127.0.0.1:1234/v1" : "");
  $("model").value = same ? prefs.model : "";
  $("key").value = same ? prefs.key : "";
  $("key").placeholder = compatible ? "Optional for a local server" : placeholder(kind);
  $("visionNote").textContent = local
    ? "Find image-capable models installed in Ollama. Practice uses its own offline planner unless you select the option above."
    : "Glide asks before sending your task and window images. Keys stay in memory until you close Glide.";
  err("");
}

function speechChanged() {
  const local = $("speech").value === "local";
  $("speechBaseGroup").hidden = !local;
  $("speechKeyGroup").hidden = $("speech").value !== "openai";
  $("speechKey").placeholder = placeholder("openai");
  $("voiceNote").textContent = $("speech").value === "system"
    ? "Uses installed system speech recognition. If your language is unavailable, choose a local Whisper server or type your task."
    : local
    ? "Requires a running OpenAI-compatible Whisper server on 127.0.0.1 or [::1]. Audio goes only to that server."
    : "Each recorded clip goes to api.openai.com for transcription. This is independent of your vision model.";
}

async function discover() {
  const ticket = ++discovery;
  $("discover").disabled = true;
  $("discover").textContent = "Looking…";
  $("found").hidden = true;
  err("");
  try {
    const names = await call("Models", $("base").value.trim());
    if (ticket !== discovery) return;
    $("found").replaceChildren();
    $("modelOptions").replaceChildren();
    if (!names.length) $("found").textContent = "No local vision models found.";
    for (const name of names) {
      const button = node("button", name);
      button.onclick = () => {
        $("model").value = name;
        $("found").hidden = true;
      };
      $("found").append(button);
      $("modelOptions").append(new Option(name));
    }
    $("found").hidden = false;
  } catch (e) {
    if (ticket === discovery) err(errorText(e));
  } finally {
    if (ticket === discovery) {
      $("discover").disabled = false;
      $("discover").textContent = "Find models";
    }
  }
}

function validBase(text, local) {
  try {
    const u = new URL(text);
    const loop = ["127.0.0.1", "[::1]"].includes(u.hostname);
    return !u.username && !u.password && !u.search && !u.hash &&
      (!local || loop) && (u.protocol === "https:" || (loop && u.protocol === "http:"));
  } catch { return false; }
}
function save() {
  const kind = $("kind").value;
  const local = kind === "ollama";
  const base = $("base").value.trim();
  const speech = $("speech").value;
  const speechBase = $("speechBase").value.trim();
  const model = $("model").value.trim();
  if ((local || kind === "compatible") && !validBase(base, local)) {
    tab(false);
    return err(local ? "Use a local Ollama address such as " + defaultBase : "Enter an HTTPS or loopback API base URL.");
  }
  if ($("useModel").checked && !model) {
    tab(false);
    return err("Choose a model for practice or clear the practice option.");
  }
  if (speech === "local" && !validBase(speechBase, true)) {
    tab(true);
    return err("Enter a local Whisper address such as " + whisper);
  }
  const settings = {
    kind, model, base: local || kind === "compatible" ? base : "",
    useModel: $("useModel").checked, edge: Number($("edge").value), limit: Number($("limit").value),
    speech, speechBase: speech === "local" ? speechBase : whisper, readAloud: $("readAloud").checked
  };
  try { localStorage.setItem(store, JSON.stringify(settings)); } catch { /* session-only */ }
  prefs = {...settings, key: local ? "" : $("key").value.trim(),
    speechKey: speech === "openai" ? $("speechKey").value.trim() : ""};
  $("preferences").close();
  changed();
}

export function openSettings(voice = false) {
  tab(voice);
  for (const key of ["kind", "edge", "limit", "speech", "speechBase", "speechKey"]) $(key).value = prefs[key];
  for (const key of ["useModel", "readAloud"]) $(key).checked = prefs[key];
  providerChanged();
  speechChanged();
  $("preferences").showModal();
}

export function initSettings(details, onChanged) {
  info = details;
  $("version").textContent = details.version ? "Glide " + details.version : "";
  changed = onChanged;
  $("modelTab").onclick = () => tab(false);
  $("voiceTab").onclick = () => tab(true);
  $("kind").onchange = providerChanged;
  $("speech").onchange = speechChanged;
  $("base").oninput = () => {
    $("key").value = "";
    $("found").hidden = true;
    $("discover").disabled = false;
    $("discover").textContent = "Find models";
    ++discovery;
  };
  $("discover").onclick = discover;
  $("save").onclick = save;
  $("provider").onclick = $("settings").onclick = () => openSettings();
  $("preferences").onclose = () => {
    ++discovery;
    $("key").value = $("speechKey").value = "";
  };
}
