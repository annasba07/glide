// Transfer ~43 ms batches at 48 kHz. Posting every 128-sample render
// quantum would wake the UI thread 375 times a second.
class GlideRecorder extends AudioWorkletProcessor {
  constructor(options) {
    super();
    this.batch = new Float32Array(2048);
    this.used = 0;
    this.left = options.processorOptions.maxFrames;
    this.port.onmessage = () => this.finish();
  }
  flush() {
    if (this.used) {
      const audio = this.batch.subarray(0, this.used);
      this.port.postMessage(audio, [audio.buffer]);
      this.batch = new Float32Array(2048);
      this.used = 0;
    }
  }
  finish() {
    if (this.done) return;
    this.done = true;
    this.flush();
    this.port.postMessage(null);
  }
  process(inputs) {
    if (this.done) return false;
    const audio = inputs[0]?.[0];
    if (!audio) return true;
    let pos = 0;
    while (pos < audio.length && this.left > 0) {
      const n = Math.min(this.left, audio.length - pos, this.batch.length - this.used);
      this.batch.set(audio.subarray(pos, pos + n), this.used);
      this.used += n;
      pos += n;
      this.left -= n;
      if (this.used === this.batch.length) this.flush();
    }
    if (this.left === 0) this.finish();
    // Leave the output silent so the microphone never plays through.
    return !this.done;
  }
}
registerProcessor("glide-recorder", GlideRecorder);
