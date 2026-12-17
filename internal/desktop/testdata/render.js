// Optional native-only diagnostic. Run after the real assertions. A hidden
// region is a way to attribute redraw cost, never a latency result.
async function profileRender() {
  chooseMode("Practice");
  const styles = [
    ["normal", ""],
    ["stage-layer", "#stage{transform:translateZ(0)!important}#panel,#screen{transform:none!important}"],
    ["layers", "#stage,#screen,#panel{transform:translateZ(0)!important}"],
    ["no-shadow", "*{box-shadow:none!important;transition:none!important}"],
    ["plain", "#stage{background-image:none}#frame,#screen{border-radius:0;box-shadow:none}"],
    ["hide-preview", "#stage{visibility:hidden!important}"],
    ["hide-panel", "#panel{visibility:hidden!important}"],
    ["hide-both", "main{visibility:hidden!important}"],
  ];
  const style = document.createElement("style");
  document.head.appendChild(style);
  const profiles = [];
  for (let round = 0; round < 16; round++) {
    for (let j = 0; j < styles.length; j++) {
      const [label, css] = styles[(j + round) % styles.length];
      style.textContent = css;
      const original = await prepare("three");
      const s = await tap("three", "run", original);
      profiles.push({...s, case:label});
    }
  }
  style.remove();
  return profiles;
}
