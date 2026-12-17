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
  task.value = name !== "three" ? 'check "Camera"' : "Pack everything";
  task.dispatchEvent(new Event("input"));
  await nextPaint();
  if ($("run").disabled || $("run").hidden) throw Error("run unavailable");
  return original;
}
async function tap(name, button, original) {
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
  return {case:name, feedback:(await response) - start, result:result - start, paint:paint - start};
}
async function run() {
  const samples = [], idle = [];
  let error = "";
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
    $("mode").click();
    const review = [...$("modeChoices").querySelectorAll("button")].find(b =>
      b.querySelector("b").textContent === "Review");
    review.click();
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
    // Measure idle two-frame cadence separately after all trials. Never
    // subtract it from a timing or discard a slow user interaction.
    for (let i = 0; i < 24; i++) {
      const start = performance.now();
      idle.push((await nextPaint()) - start);
    }
  } catch (e) { error = String(e); }
  if (typeof nativeReport === "function") return nativeReport({samples, idle, error});
  await fetch("/latency", {
    method:"POST", headers:{"X-Practice":"1"}, body:JSON.stringify({samples, idle, error})
  });
}
run();
