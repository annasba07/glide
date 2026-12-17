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
const readStrip = query => fetch("/test-strip?" + query, {headers:{"X-Practice":"1"}});
async function waitForStrip(target) {
  const response = await readStrip("target=" + target + "&stamp=" + Date.now());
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
    if (!nativeProbe) {
      ["x", "y", "step"].forEach((key, i) => query.set(key, Math.round(coords[i] * scale)));
    }
    const response = await readStrip(query);
    if (!response.ok) throw Error("Pixel observer unavailable");
    announced = true;
  }
  // Keep the unchecked and checked states visible to the independent
  // observer. These pauses are outside the start/end of each interaction.
  const from = sample ? await waitForStrip("before") : 0;
  // The observer clock starts at the last confirmed unchecked image.
  // Include the trip back to this function in its upper bound.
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
  const through = sample ? await waitForStrip(name) : 0;
  return {case:name, from, through, feedback:(await response) - start, result:result - start, paint:paint - start};
}
function chooseMode(name) {
  $("mode").click();
  const mode = [...$("modeChoices").querySelectorAll("button")].find(b =>
    b.querySelector("b").textContent === name);
  mode.click();
}

async function pendingStep(name, button, condition) {
  const heading = $("heading").textContent;
  const edit = ["field-apply", "pair-next", "pair-finish"].includes(name);
  const appliedCount = () => $("steps").querySelectorAll("li:not(.pending)").length;
  const before = edit ? appliedCount() : 0;
  const start = performance.now();
  $(button).click();
  const response = until(() => $("heading").textContent !== heading, name + " feedback").then(nextPaint);
  // On Windows the test host independently reads the three native fields
  // before delivering this update. An invalidated review has no input.
  const sent = edit && until(() => appliedCount() > before || condition(), "edit sent")
    .then(async at => appliedCount() > before ? {sent:at-start, sentPaint:await nextPaint()-start} : {});
  const result = await until(condition, name);
  if ((name.startsWith("pair-") || name.startsWith("field")) && !name.endsWith("consent")) await $("screen").decode();
  const paint = await nextPaint();
  return {case:name, feedback:(await response) - start, result:result - start, paint:paint - start, ...await sent};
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
    const n = typeof nativeReport === "function" ? nativeTrials : Number(new URL(location.href).searchParams.get("trials"));
    for (let i = 0; i < n; i++) {
      for (const name of i%2 ? ["three","one"] : ["one","three"]) {
        samples.push(await tap(name, "run", await prepare(name)));
      }
    }
    if (probe) await readStrip("stop=1");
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
    const checkTimingLabels = async (...labels) => {
      const stats = $("stats");
      stats.open = true;
      await until(() => stats.querySelectorAll("dd").length > 0 &&
        !stats.textContent.includes("Measuring"), "Run details");
      for (const label of ["First UI response", ...labels, "Run to result"]) {
        const row = [...stats.querySelectorAll("dt")].find(e => e.textContent.startsWith(label));
        if (!row || !/^[<]?[0-9]+(\.[0-9]+)? (ms|s)$/.test(row.nextElementSibling.textContent))
          throw Error("Missing latency in Run details for " + label);
      }
      stats.open = false;
    };
    await checkTimingLabels("Run to first review", "Stop to result");
    // Hold the real image decode, then remove the preview between
    // review and approval. Neither state may authorize a practice input.
    await prepare("review");
    const screen = $("screen");
    const decode = screen.decode.bind(screen);
    let release;
    const held = new Promise(resolve => { release = resolve; });
    screen.decode = async () => { await held; await decode(); };
    $("run").click();
    await until(() => $("heading").textContent === "Your approval", "held approval");
    await nextPaint();
    if (!$("approve").disabled || !$("approval").hidden) throw Error("Review enabled before decode");
    $("approve").click();
    delete screen.decode;
    release();
    await until(() => !$("approval").hidden && !$("approve").disabled, "decoded review");
    screen.removeAttribute("src");
    $("approve").click();
    await until(() => !$("task").disabled, "invalidated review");
    if ($("heading").textContent !== "Stopped" || $("steps").children.length)
      throw Error("Input authorized without its matching preview");
    // Inspect the separate measurements between a plan, its three
    // individual approvals and the result. Keep human waits out of them.
    await prepare("three");
    $("run").click();
    for (let i = 0; i < 4; i++) {
      await until(() => !$("approval").hidden && !$("approve").disabled, "practice plan");
      if ($("approve").textContent !== (i ? "Allow once" : "Accept plan"))
        throw Error("Wrong practice review");
      await nextPaint();
      $("approve").click();
    }
    await until(() => !$("task").disabled && $("heading").textContent === "Verified", "three approvals");
    await checkTimingLabels("Run to first review", "Approval 1 to next review",
      "Approval 2 to next review", "Approval 3 to next review", "Last approval to result");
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
    await checkTimingLabels("Run to consent", "Start task to result", "Stop to result");
    Object.assign(settings.prefs, saved);
    // Install the replacement before any microphone click. Hold permission
    // open, discard, then return a synthetic stream. The application must
    // release it even though the requesting session is already gone.
    let grant = null, released = 0;
    const fake = {getUserMedia: () => new Promise(resolve => { grant = resolve; })};
    Object.defineProperty(navigator, "mediaDevices", {value:fake, configurable:true});
    if (navigator.mediaDevices !== fake) throw Error("Could not isolate microphone test");
    const initialText = $("task").value;
    Object.assign(settings.prefs, {speech:"system"});
    $("mic").click();
    await until(() => $("consent").open && $("consentTitle").textContent === "Voice request",
      "voice prompt");
    if (grant) throw Error("Microphone opened before permission");
    for (let i = 0; i < Math.min(n, 20); i++) {
      samples.push(await pendingStep("mic-start", i ? "mic" : "allow", () =>
        !$("recording").hidden && $("micState").textContent === "Starting…" &&
        $("mic").disabled && !$("discard").disabled));
      if (!grant || $("task").value !== initialText) throw Error("Unexpected pending microphone");
      samples.push(await pendingStep("mic-discard", "discard", () =>
        $("recording").hidden && !$("task").disabled && !$("mic").disabled));
      grant({getTracks: () => [{stop: () => {released++;}}]});
      grant = null;
      await nextPaint();
      if (released !== i + 1 || $("task").value !== initialText ||
          $("heading").textContent !== "New task" || !$("recording").hidden)
        throw Error("Cancelled microphone was not released");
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
      const submit = async (prefix, task) => {
        $("task").value = task;
        $("task").dispatchEvent(new Event("input"));
        await nextPaint();
        samples.push(await pendingStep(prefix + "-consent", "run", () =>
          $("consent").open && !$("controlNotice").hidden && $("recipient").hidden));
        samples.push(await pendingStep(prefix + "-review", "allow", () => reviewable() || finished()));
      };
      const matches = (field, value) => {
        const command = $("command").textContent;
        return reviewable() && command.includes('"' + field + '"') && command.includes('"' + value + '"');
      };
      const accept = async (name, field, value, index, next) => {
        for (let attempt = 0; ; attempt++) {
          if (!matches(field, value))
            throw Error("Invalid field review " + index + " " + $("summary").textContent);
          const row = await pendingStep(name, "approve", () => reviewable() || finished());
          if (!matches(field, value)) {
            samples.push(row);
            break;
          }
          if (attempt) throw Error("Repeated stale preview");
          samples.push({...row, case:name.split("-")[0] + "-refresh"});
          await verify(index-1);
        }
        if (next ? !matches(...next) :
              $("heading").textContent !== "Verified" || !$("summary").textContent.includes("field values"))
          throw Error("Unverified form result " + index + " " + $("summary").textContent);
        await verify(index);
      };
      const command = (field, value) => 'fill "' + field + '" with "' + value + '"';
      for (let i = 0; i < n; i++) {
        const value = "Valencia " + i;
        await submit("field", command("Destination", value));
        await accept("field-apply", "Destination", value, i);
      }
      // Verify a partially completed plan before authorizing its last edit.
      // Destination must be skipped on every trial and must never change.
      for (let i = 0; i < n; i++) {
        const region = ["Region", "North " + i], hotel = ["Hotel", "Café " + i];
        const unchanged = ["Destination", "Valencia " + (n-1)];
        await submit("pair", [region, unchanged, hotel].map(p => command(...p)).join(" then "));
        await accept("pair-next", ...region, n+2*i, hotel);
        await accept("pair-finish", ...hotel, n+2*i+1);
      }
      await checkTimingLabels("Run to consent", "Start task to review", "Approval 1 to next review",
        "Last approval to edit sent", "Last approval to result");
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
