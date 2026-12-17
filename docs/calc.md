# Verify a table in LibreOffice Calc

Glide includes an optional Calc script for one specific job. It multiplies **Units** by **Price** for each item and can add a final **SUM**. You approve each formula in Calc. The script uses the open selection and the local Glide CLI. It never opens or saves a file, runs a language model, sends a screenshot or starts a listener.

## Set up a test copy

1. Use LibreOffice with its Python scripting provider enabled. Check [LibreOffice's personal script location](https://help.libreoffice.org/latest/en-US/text/sbasic/python/python_locations.html) for your profile.
2. Copy **Glide.py** and the matching CLI from the same trusted Glide package into a dedicated folder under your personal `Scripts/python` directory. Keep them side by side. The CLI is `glide-cli.exe` on Windows and `glide` on macOS. Preserve the executable permission. Do not use an executable supplied by a workbook. Keep your existing macro security settings.
3. Restart LibreOffice. Use a disposable copy of a non-sensitive workbook first. Under **Tools → Macros → Run Macro**, look for **My Macros** and **Glide**.

## Try it

Select the entire rectangle including the header and Total row. Leave the Amount cells empty.

| Item | Units | Price | Amount |
| --- | ---: | ---: | ---: |
| Pencil | 4 | 3 | |
| Binder | 3 | 8 | |
| Paper | 5 | 2 | |
| Total | | | |

Run **FillAmounts** for the three items or **FillAmountsAndTotal** to include the sum. Each prompt shows the formula, destination and expected value. Expect 12, 24 and 10, with a total of 46. The column positions and starting row can vary. Check the table before saving.

## Scope and failure behavior

- Select one visible rectangle with a header, 1 to 64 data rows and one final row labeled Total in the Item column. The selection can be 4 to 20 columns wide. Include one each of Item, Units, Price and Amount. Header matching ignores case and surrounding spaces.
- Use literal item names, whole units from 1 to 9,999, and nonnegative numeric prices up to 99,999.99 with at most two decimal places. Use an editable sheet with automatic calculation enabled and unmerged destinations.
- Glide sends the selection's formulas and values to its local CLI over private standard input. They are held in memory. A selection may include additional sensitive columns. Keep them outside the selection if possible.
- After approval the CLI rechecks the selection. It expects the exact new formula, a matching numeric result within 0.0005 of the calculated value and unchanged inputs and values everywhere else in the selection. Formatting, other cells outside the selection and external effects are outside this check. A workbook can recalculate or run its own code on edit.
- Declining or failing a check stops further work. Earlier changes remain. To resume, review the table and run the macro again. It skips exact matches and refuses conflicting destinations. There is no automatic rollback.
- The script and its subprocess have been exercised with LibreOffice Calc in a Linux container. Packaging for Windows and macOS does not establish compatibility with every local LibreOffice, Python or application sandbox configuration.
