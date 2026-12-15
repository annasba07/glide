const listeners = new Map();
export const Window = {Minimise() {}, ToggleMaximise() {}, Close() {}};
export const Events = {On(key, fn) { listeners.set(key, fn); }};
export const Call = {
  async ByName(method, ...args) {
    const response = await fetch("/test/" + method.split(".").at(-1), {
      method: "POST", headers: {"X-Practice": "1"}, body: JSON.stringify(args)
    });
    if (!response.ok) throw Error("Practice harness unavailable");
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let rest = "";
    for (;;) {
      const {value, done} = await reader.read();
      if (done) break;
      const parts = (rest + value).split("\n");
      rest = parts.pop();
      for (const part of parts) {
        const line = JSON.parse(part);
        if (line.error) throw Error(line.error);
        if ("result" in line) return line.result;
        listeners.get("glide:update")?.({data:line.event});
      }
    }
    throw Error("Incomplete practice response");
  }
};
