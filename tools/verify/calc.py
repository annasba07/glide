"""Run only in the networkless desktop created by tools/verify/calc.sh."""
import json
import os
from pathlib import Path
import random
import shutil
import subprocess
import time

import uno

if (os.environ.get("GLIDE_CALC_SANDBOX") != "1" or os.environ.get("DISPLAY") != ":77"
        or os.getuid() != 1000 or set(os.listdir("/sys/class/net")) != {"lo"}
        or Path("/mnt/c").exists() or Path("/mnt/wslg").exists()):
    raise SystemExit("Use the disposable Calc sandbox")

# Install only into this test's ephemeral profile. Use an additional
# test-only entry point for timing and fault injection. The release adapter
# contains no auto-approval or test flags.
source = Path(__file__).resolve().parent
home = Path.home()
profile = home / ".config/libreoffice/4/user"
scripts = profile / "Scripts/python"
scripts.mkdir(parents=True)
for f in ("Glide.py", "glide"):
    shutil.copy2(source / f, scripts / f)
profile.joinpath("registrymodifications.xcu").write_text("""<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry">
<item oor:path="/org.openoffice.Office.Common/Misc"><prop oor:name="ShowTipOfTheDay" oor:op="fuse"><value>false</value></prop></item>
</oor:items>""")
(scripts / "Measured.py").write_text((scripts / "Glide.py").read_text() + '''
def Measure(options):
    import time
    total, fault = json.loads(options)
    doc = XSCRIPTCONTEXT.getDocument()
    area = doc.getCurrentSelection()
    start = time.perf_counter()
    now = lambda: round((time.perf_counter() - start)*1000, 3)
    approvals = []
    def approve(edit, remaining):
        approvals.append(now())
        if fault == "change" and len(approvals) == 1:
            area.getCellByPosition(1,2).Value = 17
        if fault == "move":
            doc.CurrentController.select(area.getCellByPosition(0,0))
        return not (fault == "decline" or fault == "interrupt" and len(approvals) == 2)
    try:
        n = _run(doc, total, approve)
        return json.dumps([n, approvals, now(), ""])
    except Stopped as e:
        return json.dumps([-1, approvals, now(), str(e)])
g_exportedScripts = Measure,
''')

# The UNO pipe exists only in the disposable container. The adapter uses
# the local macro context and does not need, start or connect to a listener.
proc = subprocess.Popen(["libreoffice", "--nologo", "--nodefault", "--norestore",
                         "--nofirststartwizard", "--accept=pipe,name=glidetest;urp;StarOffice.ComponentContext"])
local = uno.getComponentContext()
resolver = local.ServiceManager.createInstanceWithContext("com.sun.star.bridge.UnoUrlResolver", local)
for _ in range(120):
    try:
        ctx = resolver.resolve("uno:pipe,name=glidetest;urp;StarOffice.ComponentContext")
        break
    except Exception:
        time.sleep(0.1)
else:
    raise RuntimeError("Calc startup failed")
desktop = ctx.ServiceManager.createInstanceWithContext("com.sun.star.frame.Desktop", ctx)
doc = desktop.loadComponentFromURL("private:factory/scalc", "_blank", 0, ())
sheet = doc.Sheets[0]
sheet.getCellByPosition(0, 0).String = "Outside the selection"
path = home / "Synthetic.ods"
doc.storeAsURL(uno.systemPathToFileUrl(str(path)), ())
saved = path.read_bytes()
macro = doc.getScriptProvider().getScript("vnd.sun.star.script:Measured.py$Measure?language=Python&location=user")


def run(total=True, fault=""):
    return json.loads(macro.invoke((json.dumps((total, fault)),), (), ())[0])


def place(left, top, data):
    table = sheet.getCellRangeByPosition(left, top, left+len(data[0])-1, top+len(data)-1)
    table.setDataArray(tuple(tuple(row) for row in data))
    doc.CurrentController.select(table)
    return table


def address(table, col, row):
    return table.getCellByPosition(col, row).AbsoluteName.split(".")[-1].replace("$", "")


def outside():
    assert sheet.getCellByPosition(0, 0).String == "Outside the selection"
    assert path.read_bytes() == saved


def variations():
    rng = random.Random(314159)
    first, elapsed = [], []
    for i in range(36):
        names = ["Item", "Units", "Price", "Amount"] + ["Code", "Team"][:i % 3]
        rng.shuffle(names)
        body = [dict(Item="Part " + str(j), Units=rng.randrange(1, 200),
                     Price=rng.randrange(0, 90000)/100, Amount="", Code="A", Team="PE")
                for j in range(1 + rng.randrange(8))]
        grid = [[n.upper() if i % 2 else n for n in names]]
        grid.extend([[v[n] for n in names] for v in body])
        grid.append(["Total" if n == "Item" else "" for n in names])
        table = place(rng.randrange(0, 37), 2+i*12, grid)
        before = table.getFormulaArray()
        total = i % 3 != 1
        n, prompts, ms, reason = run(total)
        assert not reason and n == len(body)+int(total) == len(prompts), (i,n,reason)
        # Derive references independently using Calc's actual cell names.
        inputs, values = table.getFormulaArray(), table.getDataArray()
        qty, price, out = (names.index(k) for k in ("Units", "Price", "Amount"))
        for row in range(len(grid)):
            for col in range(len(names)):
                if col != out or row == 0 or row == len(body)+1 and not total:
                    assert before[row][col] == inputs[row][col] and values[row][col] == grid[row][col]
                elif row <= len(body):
                    assert inputs[row][col] == "=" + address(table,qty,row) + "*" + address(table,price,row)
                    assert abs(values[row][col] - grid[row][qty] * grid[row][price]) < 0.0001
                else:
                    assert inputs[row][col] == "=SUM(" + address(table,col,1) + ":" + address(table,col,len(body)) + ")"
                    assert abs(values[row][col] - sum(v["Units"]*v["Price"] for v in body)) < 0.0001
        repeat = run(total)
        assert repeat[:2] == [0, []], repeat
        outside()
        first.append(prompts[0])
        elapsed.append(ms)
        print(json.dumps(dict(trial=i+1, first=prompts[0], verified=ms, edits=n)))
    for name, v in [("first review",first),("verified",elapsed)]:
        v.sort()
        print(name, "n", len(v), "median", v[17], "p95", v[34], "max", v[-1], "misses", sum(x>=100 for x in v))
        assert v[34] < 100


def guards():
    for i, kind in enumerate(["occupied","duplicate","text","negative","hardcoded","merged",
                              "change","move","decline","interrupt","hidden"]):
        grid = [["Item","Units","Price","Amount"],["Paper",2,4,""],["Ink",3,6,""],["Total","","",""]]
        if kind == "occupied":
            grid[2][3] = 23
        if kind == "duplicate":
            grid[0][0] = "Price"
        if kind == "text":
            grid[2][2] = "pending"
        if kind == "negative":
            grid[2][1] = -2
        if kind == "hardcoded":
            grid[1][3] = 8
        top = 500+i*8
        area = place(0, top, grid)
        if kind == "merged":
            sheet.getCellRangeByPosition(3, top+2, 4, top+2).merge(True)
        if kind == "hidden":
            area.Rows.getByIndex(1).IsVisible = False
        before = [list(row) for row in area.getFormulaArray()]
        count, prompts, ms, reason = run(fault=kind)
        assert reason and count == -1, (kind,count,reason)
        if kind == "change":
            before[2][1] = "17"  # change injected during review
        if kind == "interrupt":
            before[1][3] = "=" + address(area,1,1) + "*" + address(area,2,1)
        assert before == [list(row) for row in area.getFormulaArray()], (kind,reason)
        if kind == "interrupt":
            n, approvals, _, reason = run()
            assert n == len(approvals) == 2 and area.getDataArray()[-1][-1] == 26
            assert area.getFormulaArray()[1][3] == before[1][3]
        outside()
        print("guard",kind,"passed",len(prompts),"reviews")


try:
    variations()
    guards()
    print("PASS 36 tables, 36 no-op reruns, 11 guard cases and one resume")
finally:
    doc.setModified(False)
    doc.close(True)
    desktop.terminate()
    proc.wait(timeout=10)
