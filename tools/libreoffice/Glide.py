"""Optional LibreOffice Calc adapter. Run from My Macros on a selected table.

The Go process checks the whole selection before and after each approved
edit. This adapter only assigns a single, locally generated arithmetic formula.
It never opens or saves a document, starts a server, or evaluates user code.
"""
import json
import os
from pathlib import Path
import re
import subprocess

import uno


class Stopped(Exception):
    pass


def _require(ok, reason):
    if not ok:
        raise Stopped(reason)


def _cli():
    src = uno.fileUrlToSystemPath(__file__) if __file__.startswith("file:") else __file__
    path = Path(src)
    _require(path.is_absolute(), "Run Glide from your local My Macros folder.")
    exe = path.resolve().with_name("glide-cli.exe" if os.name == "nt" else "glide")
    _require(exe.is_file(), "Place the Glide CLI beside Glide.py in My Macros.")
    return str(exe)


def _address(r):
    return (r.Sheet, r.StartColumn, r.StartRow, r.EndColumn, r.EndRow)


def _table(doc):
    _require(doc.supportsService("com.sun.star.sheet.SpreadsheetDocument"),
             "Open the inventory in Calc first.")
    table = doc.getCurrentSelection()
    _require(hasattr(table, "getRangeAddress"), "Select a single rectangular table.")
    sheet, x, y, right, bottom = _address(table.getRangeAddress())
    _require(3 <= bottom - y + 1 <= 66 and 4 <= right - x + 1 <= 20,
             "Include the column headers, up to 64 items and the Total row.")
    return table, sheet, x, y


def _snapshot(doc, original):
    table, index, x, y = _table(doc)
    sheet = table.getSpreadsheet()
    # UNO can hand out unequal proxies for the same sheet. Bind to the
    # original document and range, and compare sheet index and name.
    active = doc.getCurrentController().getActiveSheet()
    _require(index == original.getRangeAddress().Sheet == active.getRangeAddress().Sheet and
             sheet.getName() == original.getName() == active.getName() and
             not doc.isReadonly() and not sheet.isProtected() and doc.isAutomaticCalculationEnabled(),
             "Keep the same editable sheet selected with automatic calculation on.")
    visible = table.queryVisibleCells().getRangeAddresses()
    _require(len(visible) == 1 and _address(visible[0]) == _address(table.getRangeAddress()),
             "Select a table without filtered or hidden rows and columns.")
    return dict(sheet=sheet.getName(), x=x, y=y, inputs=table.getFormulaArray(), values=table.getDataArray())


def _unmerged(table, row, col):
    _require(0 <= col < table.Columns.Count and 0 < row < table.Rows.Count,
             "The proposed cell is outside the selection.")
    cell = table.getCellByPosition(col, row)
    cursor = table.getSpreadsheet().createCursorByRange(cell)
    cursor.collapseToMergedArea()
    _require(_address(cursor.getRangeAddress()) == _address(cell.getRangeAddress()),
             "The destination is merged.")
    return cell


def _destination(table, edit):
    cell = _unmerged(table, edit["row"], edit["column"])
    _require(cell.AbsoluteName.rsplit(".", 1)[-1].replace("$", "") == edit["cell"],
             "The target address changed.")
    _require(cell.getFormula() == "" and cell.getType().value == "EMPTY",
             "The proposed cell is occupied.")
    return cell


def _run(doc, total, approve):
    table, _, _, _ = _table(doc)
    sheet = table.getSpreadsheet()
    original = _address(table.getRangeAddress())
    args = [_cli(), "sheet"] + (["--total"] if total else [])
    proc = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                            stderr=subprocess.DEVNULL, close_fds=True,
                            creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))

    def exchange(phase):
        _require(_address(table.getRangeAddress()) == original, "The selected area moved.")
        msg = dict(phase=phase, range=_snapshot(doc, sheet))
        data = json.dumps(msg, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode()
        _require(len(data) < 1 << 20, "The selected table is too large.")
        proc.stdin.write(data + b"\n")
        proc.stdin.flush()
        reply = json.loads(proc.stdout.readline(4096))
        if reply["phase"] == "stopped":
            raise Stopped(reply["reason"])
        return reply

    try:
        reply = exchange("start")
        if reply["phase"] == "review":
            # A merged destination late in the plan must stop the first write.
            for row in range(1, table.Rows.Count):
                _unmerged(table, row, reply["edit"]["column"])
        while reply["phase"] == "review":
            edit = reply["edit"]
            ref = r"[A-Z]{1,3}[1-9][0-9]{0,6}"
            _require(re.fullmatch(ref, edit["cell"]) and re.fullmatch(
                rf"=(?:{ref}\*{ref}|SUM\({ref}:{ref}\))", edit["formula"]),
                "Unexpected arithmetic proposal.")
            _destination(table, edit)
            if not approve(edit, reply["remaining"]):
                raise Stopped("Declined. Earlier verified changes remain unsaved.")
            granted = exchange("approved")
            _require(granted["phase"] == "apply" and granted["edit"] == edit,
                     "The plan changed during review.")
            cell = _destination(table, edit)
            cell.setFormula(edit["formula"])
            _require(cell.getError() == 0, "Calc reported a formula error.")
            reply = exchange("applied")
        _require(reply["phase"] == "verified", "The selection could not be verified.")
        return reply["verified"]
    finally:
        proc.stdin.close()
        try:
            proc.wait(timeout=2)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
        proc.stdout.close()


def _start(total):
    from com.sun.star.awt.MessageBoxButtons import BUTTONS_OK, BUTTONS_YES_NO, DEFAULT_BUTTON_NO
    from com.sun.star.awt.MessageBoxResults import YES
    from com.sun.star.awt.MessageBoxType import INFOBOX, QUERYBOX
    doc = XSCRIPTCONTEXT.getDocument()
    parent = doc.getCurrentController().getFrame().getContainerWindow()

    def show(message, ask=False):
        box = parent.getToolkit().createMessageBox(
            parent, QUERYBOX if ask else INFOBOX,
            BUTTONS_YES_NO | DEFAULT_BUTTON_NO if ask else BUTTONS_OK, "Glide", message)
        try:
            return box.execute() == YES
        finally:
            box.dispose()

    def approve(edit, remaining):
        return show("Enter " + edit["formula"] + " in " + edit["cell"] + "?\n" +
                    "Expected value " + format(edit["cents"] / 100, ".2f") +
                    "\n" + str(remaining) + " remaining, including this cell. Each needs approval.", True)

    try:
        count = _run(doc, total, approve)
        show("Verified the requested formulas and values. Changed " + str(count) +
             " cells. Review the table before saving.")
    except Stopped as e:
        show("Stopped. " + str(e) + "\nReview any changes before saving.")
    except Exception:
        show("Stopped. Check the selection and the Glide installation. Review any changes before saving.")


def FillAmounts(*_):
    _start(False)


def FillAmountsAndTotal(*_):
    _start(True)


g_exportedScripts = FillAmounts, FillAmountsAndTotal
