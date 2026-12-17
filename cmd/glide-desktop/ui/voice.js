// The recorder never keeps a stream between requests. Worklet audio and
// browser-native fallback chunks are converted to the same PCM format.
const limit = 20;

const hz = 16000;
const capacity = limit * hz;

// Consume each microphone batch immediately. A full recording uses a single
// bounded PCM buffer, with only a partial sample group carried across batches.
export class WaveEncoder {
  constructor(rate) {
    if (!Number.isFinite(rate) || rate < 8000 || rate > 384000) throw Error("Invalid recording sample rate.");
    this.rate = rate;
    this.data = new DataView(new ArrayBuffer(44 + capacity * 2));
    this.input = this.written = this.sum = this.start = 0;
    this.end = Math.floor(rate / hz);
  }

  put(sample) {
    const value = Math.round(sample * 32768);
    this.data.setInt16(44 + this.written * 2, Math.max(-32768, Math.min(32767, value)), true);
    this.written++;
  }

  append(chunk) {
    const n = Math.min(chunk.length, Math.floor(this.rate * limit) - this.input);
    if (this.rate < hz) {
      // Repeat samples for low-rate input. Never use an uninitialized sample.
      for (let i = 0; i < n; i++) {
        this.input++;
        while (this.written < capacity && Math.floor(this.written * this.rate / hz) < this.input) {
          this.put(chunk[i]);
        }
      }
      return;
    }
    for (let i = 0; i < n; i++) {
      this.sum += chunk[i];
      if (++this.input === this.end) {
        this.put(this.sum / (this.end - this.start));
        this.sum = 0;
        this.start = this.end;
        this.end = Math.floor((this.written + 1) * this.rate / hz);
      }
    }
  }

  finish() {
    // Fractional sample rates can produce one partial interval at the end.
    const length = Math.min(this.written, Math.floor(this.input * hz / this.rate));
    const data = this.data;
    function label(at, text) {
      for (let i = 0; i < text.length; i++) data.setUint8(at + i, text.charCodeAt(i));
    }
    label(0, "RIFF");
    data.setUint32(4, 36 + length * 2, true);
    label(8, "WAVEfmt ");
    data.setUint32(16, 16, true);
    data.setUint16(20, 1, true);
    data.setUint16(22, 1, true);
    data.setUint32(24, hz, true);
    data.setUint32(28, hz * 2, true);
    data.setUint16(32, 2, true);
    data.setUint16(34, 16, true);
    label(36, "data");
    data.setUint32(40, length * 2, true);
    const bytes = new Uint8Array(data.buffer, 0, 44 + length * 2);
    if (bytes.toBase64) return bytes.toBase64();
    let binary = "";
    for (let i = 0; i < bytes.length; i += 8192) {
      binary += String.fromCharCode.apply(null, bytes.subarray(i, i + 8192));
    }
    return btoa(binary);
  }
}

export async function record(signal, tick, finish) {
  if (!navigator.mediaDevices?.getUserMedia) {
    throw Error("Microphone access is unavailable. Try system dictation in the task field.");
  }
  const stream = await navigator.mediaDevices.getUserMedia({audio: {channelCount: 1}, video: false});
  let context, source, processor, timer, drained, closed = false;
  function close() {
    if (closed) return;
    closed = true;
    clearInterval(timer);
    for (const track of stream.getTracks()) track.stop();
    if (processor?.port) processor.port.onmessage = null;
    processor?.disconnect();
    source?.disconnect();
    context?.close().catch(() => {});
    signal.removeEventListener("abort", close);
  }
  signal.addEventListener("abort", close, {once: true});
  try {
    signal.throwIfAborted();
    context = new AudioContext();
    await context.resume();
    const rate = context.sampleRate;
    const encoder = new WaveEncoder(rate);
    source = context.createMediaStreamSource(stream);
    if (context.audioWorklet) {
      try {
        await context.audioWorklet.addModule("./recorder.js");
        processor = new AudioWorkletNode(context, "glide-recorder", {
          processorOptions: {maxFrames: rate * limit}
        });
        drained = new Promise(resolve => {
          processor.port.onmessage = e => {
            if (e.data !== null) encoder.append(e.data);
            else {
              resolve();
              finish();
            }
          };
        });
      } catch { /* Some system webviews only support ScriptProcessor. */ }
    }
    if (!processor) {
      processor = context.createScriptProcessor(2048, 1, 1);
      let remaining = rate * limit;
      processor.onaudioprocess = e => {
        if (closed || remaining <= 0) return;
        const data = e.inputBuffer.getChannelData(0);
        remaining = Math.max(0, remaining - data.length);
        encoder.append(data);
        if (remaining === 0) finish();
      };
    }
    signal.throwIfAborted();
    source.connect(processor);
    processor.connect(context.destination);
    const start = performance.now();
    timer = setInterval(() => {
      const seconds = Math.floor((performance.now() - start) / 1000);
      tick(seconds);
      if (seconds >= limit) finish();
    }, 200);
    return async () => {
      clearInterval(timer);
      try {
        if (drained && !closed) {
          // Include the last partial batch, even for a quick tap.
          processor.port.postMessage("finish");
          await Promise.race([drained, new Promise(resolve => setTimeout(resolve, 120))]);
        }
      } finally { close(); }
      signal.throwIfAborted();
      return encoder.finish();
    };
  } catch (err) {
    close();
    throw err;
  }
}

let activeSpeech;
// Do not initialize the system speech service on every Run or Stop.
// Only Glide's own pending utterance needs cancellation.
export function stopSpeech() {
  if (!activeSpeech) return;
  const {synthesizer} = activeSpeech;
  activeSpeech = null;
  try { synthesizer.cancel(); } catch { /* never delay an input stop */ }
}

export function speak(text) {
  const synthesizer = globalThis.speechSynthesis;
  const voice = synthesizer?.getVoices().find(v => v.localService && v.lang.startsWith("en"));
  if (!voice) throw Error("No on-device English voice is available.");
  const utterance = new SpeechSynthesisUtterance(text);
  utterance.voice = voice;
  stopSpeech();
  const current = {synthesizer, utterance};
  utterance.onend = utterance.onerror = () => {
    if (activeSpeech === current) activeSpeech = null;
  };
  activeSpeech = current;
  try { synthesizer.speak(utterance); }
  catch (e) { activeSpeech = null; throw e; }
}
