// Only loaded by TestFeedbackLatency in the offline practice harness.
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
async function measure(name) {
  $("refresh").click();
  await until(() => !$("frame").hidden && !$("refresh").disabled, "refresh");
  await $("screen").decode();
  const original = $("screen").src;
  const task = $("task");
  task.value = name === "one" ? 'check "Camera"' : "Pack everything";
  task.dispatchEvent(new Event("input"));
  await nextPaint();
  if ($("run").disabled || $("run").hidden) throw Error("run unavailable");
  const heading = $("heading").textContent;
  const start = performance.now();
  $("run").click();
  const response = until(() => $("heading").textContent !== heading, "feedback").then(nextPaint);
  const result = await until(() => !$("summary").hidden && !$("task").disabled, "result");
  if (!["Verified", "Complete"].includes($("heading").textContent) ||
      !$("summary").textContent.startsWith("Verified") || $("screen").src === original ||
      $("steps").querySelectorAll("li").length !== (name === "one" ? 1 : 3)) {
    throw Error("unexpected state " + $("heading").textContent + " / " + $("summary").textContent +
      " / " + $("steps").textContent);
  }
  await $("screen").decode();
  const paint = await nextPaint();
  return {case:name, feedback:(await response) - start, result:result - start, paint:paint - start};
}
async function run() {
  const samples = [];
  let error = "";
  try {
    await until(() => !$("frame").hidden && !$("refresh").disabled, "startup");
    const n = typeof nativeReport === "function" ? 30 : Number(new URL(location.href).searchParams.get("trials"));
    for (let i = 0; i < n; i++) {
      for (const name of i%2 ? ["three","one"] : ["one","three"]) {
        samples.push(await measure(name));
      }
    }
  } catch (e) { error = String(e); }
  if (typeof nativeReport === "function") return nativeReport({samples, error});
  await fetch("/latency", {
    method:"POST", headers:{"X-Practice":"1"}, body:JSON.stringify({samples, error})
  });
}
run();
