// Loaded only by the two offline practice harnesses.
const $ = id => document.getElementById(id);
const nextPaint = () => new Promise(resolve =>
  requestAnimationFrame(() => requestAnimationFrame(() => resolve(performance.now()))));
function until(condition, what) {
  return new Promise((resolve, reject) => {
    const observer = new MutationObserver(check);
    const timer = setTimeout(() => {
      observer.disconnect();
      reject(Error(what + " timed out at " + $("heading").textContent +
        " / " + $("message").textContent + " / " + $("loading").textContent));
    }, 8000);
    function check() {
      if (!condition()) return;
      observer.disconnect();
      clearTimeout(timer);
      resolve(performance.now());
    }
    observer.observe(document.body, {childList:true, attributes:true, subtree:true});
    check();
  });
}
async function prepare(name) {
  $("refresh").click();
  await until(() => !$("frame").hidden && !$("refresh").disabled, "refresh");
  await $("screen").decode();
  const original = $("screen").src;
  const task = $("task");
  task.value = name === "three" ? "Pack everything" : name === "ask" ?
    "What is left to pack?" : 'check "Camera"';
  task.dispatchEvent(new Event("input"));
  await nextPaint();
  if ($("run").disabled || $("run").hidden) throw Error("run unavailable");
  return original;
}
const nativeProbe = typeof observeNative === "boolean" && observeNative;
const probe = nativeProbe || (typeof observePixels === "boolean" && observePixels);
let announced = false;
async function waitForStrip(target) {
  const response = await fetch("/test-strip?target=" + target + "&stamp=" + Date.now());
  const stamp = Number(await response.text());
  if (!response.ok || !Number.isSafeInteger(stamp) || stamp <= 0) throw Error("No matching pixels for " + target);
  return stamp;
}
async function tap(name, button, original) {
  const sample = probe && (name === "one" || name === "three");
  if (sample && !announced) {
    // Geometry of the generated practice image only. No input is sent.
    const r = $("screen").getBoundingClientRect();
    const scale = window.devicePixelRatio;
    const coords = [window.mozInnerScreenX + r.left + r.width * 77 / 1200,
      window.mozInnerScreenY + r.top + r.height * 363 / 720, r.height * 94 / 720];
    const query = new URLSearchParams({x:Math.round(r.left + r.width * 77 / 1200),
      y:Math.round(r.top + r.height * 363 / 720), step:Math.round(coords[2]), height:innerHeight});
    const response = nativeProbe ? await fetch("/test-strip?" + query) :
      await fetch("/probe", {method:"POST", headers:{"X-Practice":"1"},
        body:JSON.stringify(coords.map(v => Math.round(v * scale)))});
    if (!response.ok) throw Error("Pixel observer unavailable");
    announced = true;
  }
  // Keep the unchecked and checked states visible to the independent
  // observer. These pauses are outside the start/end of each interaction.
  const from = sample && nativeProbe ? await waitForStrip("before") : 0;
  if (sample && !nativeProbe) await nextPaint();
  const epoch = sample ? Date.now() : 0;
  const heading = $("heading").textContent;
  const start = performance.now();
  $(button).click();
  const response = until(() => $("heading").textContent !== heading, "feedback").then(nextPaint);
  const review = name === "review";
  const complete = review ?
    () => !$("approval").hidden && !$("approve").disabled :
    () => !$("summary").hidden && !$("task").disabled;
  const result = await until(complete, name);
  const changed = !review && !["decline","stop"].includes(name);
  const expected = review ? "Your approval" : changed ? "Verified" : "Stopped";
  const steps = changed ? (name === "three" ? 3 : 1) : 0;
  if ($("heading").textContent !== expected ||
      (changed && !$("summary").textContent.startsWith("Verified")) ||
      ($("screen").src !== original) !== changed ||
      $("steps").querySelectorAll("li").length !== steps ||
      (review && !$("command").textContent.includes("Camera"))) {
    throw Error(name + " unexpected state " + $("heading").textContent + " / " +
      $("summary").textContent + " / " + $("steps").textContent + " / " + $("command").textContent);
  }
  await $("screen").decode();
  const paint = await nextPaint();
  const through = sample && nativeProbe ? await waitForStrip(name) : 0;
  if (sample && !nativeProbe) await new Promise(resolve => setTimeout(resolve, 80));
  return {case:name, from, epoch, through, feedback:(await response) - start, result:result - start, paint:paint - start};
}
function chooseMode(name) {
  $("mode").click();
  const mode = [...$("modeChoices").querySelectorAll("button")].find(b =>
    b.querySelector("b").textContent === name);
  mode.click();
}

async function pendingStep(name, button, condition) {
  const heading = $("heading").textContent;
  const start = performance.now();
  $(button).click();
  const response = until(() => $("heading").textContent !== heading, name + " feedback").then(nextPaint);
  const result = await until(condition, name);
  if (["field", "field-apply", "field-review"].includes(name)) await $("screen").decode();
  const paint = await nextPaint();
  return {case:name, feedback:(await response) - start, result:result - start, paint:paint - start};
}
async function run() {
  const samples = [], idle = [];
  let error = "", profiles = [];
  try {
    await until(() => !$("frame").hidden && !$("refresh").disabled, "startup");
    // Wails creates a hidden WebView2 and shows it at navigation completion.
    if (document.hidden) await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(Error("WebView stayed hidden, no paint measurements available")), 8000);
      function visible() {
        if (document.hidden) return;
        document.removeEventListener("visibilitychange", visible);
        clearTimeout(timer);
        resolve();
      }
      document.addEventListener("visibilitychange", visible);
      visible();
    });
    const n = typeof nativeReport === "function" ? 30 : Number(new URL(location.href).searchParams.get("trials"));
    for (let i = 0; i < n; i++) {
      for (const name of i%2 ? ["three","one"] : ["one","three"]) {
        samples.push(await tap(name, "run", await prepare(name)));
      }
    }
    if (nativeProbe) await fetch("/test-strip?stop=1");
    chooseMode("Review");
    // Measure each user decision separately. No human think time or
    // extra delays are charged to the app. Use a fresh list every time.
    for (let i = 0; i < n; i++) {
      for (const decision of ["approve","decline","stop"]) {
        const original = await prepare("review");
        samples.push(await tap("review", "run", original));
        samples.push(await tap(decision, decision, original));
      }
    }
    const stats = $("stats");
    stats.open = true;
    await until(() => stats.querySelectorAll("dd").length > 0 &&
      !stats.textContent.includes("Measuring"), "Run details");
    for (const label of ["First UI response", "Run to first review", "Stop to result", "Run to result"]) {
      const row = [...stats.querySelectorAll("dt")].find(e => e.textContent.startsWith(label));
      if (!row || !/^[<]?[0-9]+(\.[0-9]+)? (ms|s)$/.test(row.nextElementSibling.textContent))
        throw Error("Missing latency in Run details for " + label);
    }
    stats.open = false;
    // Use the production transport with a loopback-only blocked endpoint.
    // The visual task is synthetic and no provider settings are saved.
    const settings = await import("./settings.js");
    const saved = {...settings.prefs};
    Object.assign(settings.prefs, {
      kind:"ollama", model:"glide-cancellation-test", useModel:true, base:pendingURL, key:""
    });
    chooseMode("Ask");
    // Both ways to close the dialog must decline. PendingModel verifies
    // the exact request count independently of what the UI reports.
    for (const dismiss of $("consent").querySelectorAll(".dismiss")) {
      const original = await prepare("ask");
      $("run").click();
      await until(() => $("consent").open, "sharing confirmation");
      dismiss.click();
      await until(() => !$("consent").open && !$("task").disabled, "cancel sharing");
      if ($("screen").src !== original || !$("activity").hidden || !$("approval").hidden)
        throw Error("Declining sharing started a task");
    }
    for (let i = 0; i < Math.min(n, 20); i++) {
      const original = await prepare("ask");
      samples.push(await pendingStep("consent", "run", () =>
        $("consent").open && $("recipient").textContent.includes(pendingURL)));
      samples.push(await pendingStep("planning", "allow", () =>
        !$("stop").hidden && $("steps").textContent.includes("Waiting for the vision model")));
      samples.push(await pendingStep("cancel", "stop", () =>
        $("heading").textContent === "Stopped" && !$("task").disabled));
      if ($("screen").src !== original || $("steps").children.length !== 0 || !$("approval").hidden)
        throw Error("Unexpected input while cancelling a read-only question");
    }
    Object.assign(settings.prefs, saved);
    if (typeof formID === "string" && formID) {
      await openForm();
      await until(() => !$("refresh").disabled && !$("frame").hidden, "temporary form");
      if ($("mode").firstElementChild.textContent !== "Guide") throw Error("Expected read-only Guide");
      for (let i = 0; i < n; i++) {
        $("task").value = 'fill "Destination" with "Valencia ' + i + '"';
        $("task").dispatchEvent(new Event("input"));
        await nextPaint();
        samples.push(await pendingStep("field", "run", () =>
          !$("task").disabled && !$("summary").hidden));
        if ($("heading").textContent !== "Next step" ||
            !$("summary").textContent.includes("Destination") ||
            !$("summary").textContent.includes("Valencia " + i) ||
            !$("approval").hidden || $("steps").children.length !== 0)
          throw Error("Invalid field suggestion " + $("summary").textContent);
      }
    }
    if (typeof writeForm === "boolean" && writeForm) {
      // This is the parent process's temporary Windows form. Prove it
      // was untouched in Guide. Then check all three controls after each
      // single-use acceptance, outside the measured interval.
      const verify = async i => {
        const response = await fetch("/test-readback?n=" + i);
        if (!response.ok || await response.text() !== "ok") throw Error("Wrong form state after trial " + i);
        await nextPaint();
      };
      await verify(-1);
      chooseMode("Review");
      const reviewable = () => !$("approval").hidden && !$("approve").disabled;
      const finished = () => !$("summary").hidden && !$("task").disabled;
      for (let i = 0; i < n; i++) {
        const value = "Valencia " + i;
        $("task").value = 'fill "Destination" with "' + value + '"';
        $("task").dispatchEvent(new Event("input"));
        await nextPaint();
        samples.push(await pendingStep("field-consent", "run", () =>
          $("consent").open && !$("controlNotice").hidden && $("recipient").hidden));
        samples.push(await pendingStep("field-review", "allow", () => reviewable() || finished()));
        for (let attempt = 0; ; attempt++) {
          const command = $("command").textContent;
          if (!reviewable() || !command.includes('"Destination"') || !command.includes('"' + value + '"'))
            throw Error("Invalid field review " + i + " " + $("summary").textContent);
          const row = await pendingStep("field-apply", "approve", () => reviewable() || finished());
          if (!reviewable()) {
            samples.push(row);
            break;
          }
          if (attempt) throw Error("Repeated stale preview");
          samples.push({...row, case:"field-refresh"});
          await verify(i-1);
        }
        if ($("heading").textContent !== "Verified" || !$("summary").textContent.includes("field values"))
          throw Error("Unverified form result " + i + " " + $("summary").textContent);
        await verify(i);
      }
    }
    // Measure idle two-frame cadence separately after all trials. Never
    // subtract it from a timing or discard a slow user interaction.
    for (let i = 0; i < 24; i++) {
      const start = performance.now();
      idle.push((await nextPaint()) - start);
    }
    if (typeof profileRender === "function") profiles = await profileRender();
  } catch (e) { error = String(e); }
  if (typeof nativeReport === "function") return nativeReport({samples, idle, profiles, error});
  await fetch("/latency", {
    method:"POST", headers:{"X-Practice":"1"}, body:JSON.stringify({samples, idle, error})
  });
}
run();
