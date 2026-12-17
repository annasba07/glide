import {Call, Events, Window} from "/wails/runtime.js";

export const $ = id => document.getElementById(id);
export const call = (name, ...args) => Call.ByName("glide/internal/desktop.Service." + name, ...args);
export const on = (name, callback) => Events.On("glide:" + name, e => callback(e.data));
export const received = token => Events.Emit("glide:received", token);
export const errorText = err => err?.message || String(err);
export function icon(name) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS(ns, "use");
  use.setAttribute("href", "icons.svg#" + name);
  svg.append(use);
  return svg;
}
export function node(tag, text) {
  const el = document.createElement(tag);
  el.textContent = text;
  return el;
}
export function choice(glyph, name, detail, action, selected = false) {
  const button = document.createElement("button");
  button.className = "choice" + (selected ? " selected" : "");
  const text = document.createElement("span");
  if (detail) text.append(node("b", name), node("small", detail));
  else text.textContent = name;
  button.append(icon(glyph), text);
  if (selected) button.append(icon("check"));
  button.onclick = action;
  return button;
}
export function setupWindow(info) {
  document.body.classList.toggle("mac", info.os === "darwin");
  $("winButtons").hidden = info.os !== "windows";
  $("min").onclick = () => Window.Minimise();
  $("max").onclick = () => Window.ToggleMaximise();
  $("close").onclick = () => Window.Close();
  $("shortcut").hidden = !info.shortcut;
  $("combo").textContent = info.os === "darwin" ? "⌘ ⇧ Space" : "Ctrl Shift Space";
  $("voiceShortcut").textContent = (info.os === "darwin" ? "⌘⇧M" : "Ctrl+Shift+M") +
    " toggles recording in Glide. After the first local recording, hold the shortcut to talk and release to finish.";
  on("shortcut", ok => $("shortcut").hidden = !ok);
}
