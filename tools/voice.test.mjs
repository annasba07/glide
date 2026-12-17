// Run with node --test tools/voice.test.mjs. No browser or microphone.
import {strict as assert} from "node:assert";
import {readFile} from "node:fs/promises";
import {test} from "node:test";

// Load the browser ES modules without needing a Node project or a bundler.
async function moduleFrom(file) {
  const source = await readFile(new URL("../cmd/glide-desktop/ui/" + file, import.meta.url));
  return import("data:text/javascript;base64," + source.toString("base64"));
}
const {WaveEncoder, record, speak, stopSpeech} = await moduleFrom("voice.js");
function wave(chunks, rate) {
  const encoder = new WaveEncoder(rate);
  for (const chunk of chunks) encoder.append(chunk);
  return encoder.finish();
}
let Processor;
globalThis.registerProcessor = (name, cls) => {
  assert.equal(name, "glide-recorder");
  Processor = cls;
};
globalThis.AudioWorkletProcessor = class {
  constructor() {
    this.sent = [];
    this.port = {postMessage: (msg, transfer) => this.sent.push(structuredClone(msg, {transfer}))};
  }
};
await moduleFrom("recorder.js");

test("browser PCM conversion, clipped peaks and header", () => {
  const b = Buffer.from(wave([Float32Array.from([-2, -1, 0]), Float32Array.from([0.5, 1, 2])], 16000), "base64");
  assert.equal(b.toString("ascii", 0, 4), "RIFF");
  assert.equal(b.toString("ascii", 8, 16), "WAVEfmt ");
  assert.equal(b.readUInt32LE(4), b.length - 8);
  assert.equal(b.readUInt16LE(20), 1);
  assert.equal(b.readUInt16LE(22), 1);
  assert.equal(b.readUInt32LE(24), 16000);
  assert.equal(b.readUInt32LE(28), 32000);
  assert.equal(b.readUInt16LE(34), 16);
  assert.equal(b.toString("ascii", 36, 40), "data");
  assert.equal(b.readUInt32LE(40), 12);
  assert.deepEqual(Array.from({length:6}, (_, i) => b.readInt16LE(44 + 2*i)), [-32768, -32768, 0, 16384, 32767, 32767]);
});

test("downsampling across input chunks, duration limit and invalid rate", () => {
  const b = Buffer.from(wave([Float32Array.of(0.25,0.5), Float32Array.of(0.75,0,0,0)], 48000), "base64");
  assert.equal(b.length, 48);
  assert.equal(b.readInt16LE(44), 16384);
  for (const rate of [8000, 16000, 44100, 48000]) {
    const max = Buffer.from(wave([new Float32Array(21*rate)], rate), "base64");
    assert.equal(max.length, 44 + 20*32000);
  }
  assert.throws(() => wave([], 0));
  assert.throws(() => wave([], NaN));
});

test("streaming preserves PCM values across uneven and fractional sample boundaries", () => {
  const samples = Float32Array.from({length: 4099}, (_, i) => Math.sin(i * 0.137) * 1.07);
  const chunks = [samples.subarray(0, 1), samples.subarray(1, 206), samples.subarray(206, 4098), samples.subarray(4098)];
  for (const rate of [8000,11025,15999,16000,16001,22050,44100,48000,96000,384000]) {
    const data = Buffer.from(wave(chunks, rate), "base64");
    const frames = Math.floor(samples.length*16000/rate);
    assert.equal(data.length, 44 + frames*2);
    for (let i = 0; i < frames; i++) {
      const start = Math.floor(i * rate / 16000);
      const end = Math.max(start + 1, Math.floor((i + 1) * rate / 16000));
      let sum = 0;
      for (let j = start; j < end; j++) sum += samples[j];
      const expected = Math.round(sum / (end - start) * 32768);
      assert.equal(data.readInt16LE(44 + i * 2), Math.max(-32768, Math.min(32767, expected)));
    }
  }
});

test("worklet batches audio, flushes exactly once, and enforces its own maximum", () => {
  const p = new Processor({processorOptions:{maxFrames:4900}});
  const part = new Float32Array(128).fill(0.25);
  for (let i = 0; i < 40; i++) p.process([[part]]);
  assert.deepEqual(p.sent.map(b => b?.length), [2048, 2048, 804, undefined]);
  assert.equal(p.sent[3], null);
  assert.equal(p.sent[2][803], 0.25);
  assert.equal(p.process([[part]]), false);
  p.port.onmessage();
  assert.equal(p.sent.length, 4);
  const q = new Processor({processorOptions:{maxFrames:48000}});
  q.process([[part]]);
  q.port.onmessage();
  assert.equal(q.sent[0].length, 128);
  assert.equal(q.sent[1], null);
});

test("late permission after cancellation closes the track", async () => {
  let stopped = 0;
  const controller = new AbortController();
  Object.defineProperty(globalThis, "navigator", {configurable:true, value:{mediaDevices:{
    getUserMedia: async () => {
      controller.abort();
      return {getTracks:() => [{stop:() => stopped++}]};
    }
  }}});
  await assert.rejects(record(controller.signal, () => {}, () => {}), {name:"AbortError"});
  assert.equal(stopped, 1);
});

test("fallback recorder consumes ephemeral buffers and releases the stream exactly once", async () => {
  const controller = new AbortController();
  let stopped = 0, closed = 0, processor;
  Object.defineProperty(globalThis, "navigator", {configurable:true, value:{mediaDevices:{
    getUserMedia: async settings => {
      assert.equal(settings.video, false);
      return {getTracks:() => [{stop:() => stopped++}]};
    }
  }}});
  class Node {
    connect() {}
    disconnect() {}
  }
  globalThis.AudioContext = class {
    sampleRate = 48000;
    async resume() {}
    async close() { closed++; }
    createMediaStreamSource() { return new Node(); }
    createScriptProcessor() { return processor = new Node(); }
  };
  try {
    const read = await record(controller.signal, () => {}, () => assert.fail("unexpected stop"));
    const chunk = new Float32Array(2048).fill(0.25);
    for (let i = 0; i < 3; i++) processor.onaudioprocess({inputBuffer:{getChannelData:()=>chunk}});
    chunk.fill(0);
    const wav = Buffer.from(await read(), "base64");
    controller.abort();
    assert.equal(wav.length, 44 + 2048*2);
    assert.equal(wav.readInt16LE(wav.length-2), 8192);
    assert.equal(stopped, 1);
    assert.equal(closed, 1);
  } finally {
    controller.abort();
    delete globalThis.AudioContext;
  }
});

test("never use a remote voice automatically", () => {
  globalThis.speechSynthesis = {getVoices:() => [{localService:false, lang:"en-US"}]};
  assert.throws(() => speak("Test"), /on-device/);
});

test("idle Stop avoids the speech service and late speech events cannot affect a new reply", () => {
  const spoken = [];
  let stops = 0;
  globalThis.SpeechSynthesisUtterance = class {};
  globalThis.speechSynthesis = {
    getVoices:() => [{localService:true, lang:"en-US"}],
    speak:u => spoken.push(u),
    cancel:() => stops++
  };
  try {
    stopSpeech();
    speak("First reply");
    assert.equal(stops, 0);
    speak("Second reply");
    assert.equal(stops, 1);
    spoken[0].onend();
    stopSpeech();
    stopSpeech();
    assert.equal(stops, 2);
    speak("Third reply");
    spoken[2].onerror();
    stopSpeech();
    assert.equal(stops, 2);
  } finally {
    delete globalThis.SpeechSynthesisUtterance;
    delete globalThis.speechSynthesis;
  }
});
