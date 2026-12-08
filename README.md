# ₱3M VAT-Threshold Gross-Receipts Monitor

A free, single-binary tool for Philippine **non-VAT** businesses. Log or import your sales and watch a running gauge toward the **₱3,000,000 VAT registration threshold** — on both measures the Tax Code actually tests — with alerts well before the line, the dates that follow if it has already gone by, and a twelve-step checklist for shifting to VAT cleanly.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. These are your own sales figures; nothing is uploaded anywhere.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

**Explainer:** <https://sreenivas-sadhu-prabhakara.github.io/p3m-vat-threshold-gross-receipts-monitor/>

## What it does

Crossing the threshold is not an event anybody announces. There is no letter, no portal warning and no counter anywhere that is watching for you. A business that has grown steadily for two years simply becomes VAT-liable one day, keeps issuing non-VAT invoices because nothing visible has changed, and finds out months later — by which time the VAT on everything sold since is owed **without the input tax credits** a registered seller would have had against it, plus surcharge, interest and penalties.

### Two measures, not one

Most spreadsheets track the calendar year. That is the wrong number for the question.

- **Section 236(G)** — the mandatory-registration rule — tests gross sales or receipts for **the past twelve months**. Any twelve consecutive months, not the calendar year. A business can cross the line across a New Year with neither year ever looking large.
- **Section 109(1)(BB)** is framed around **gross annual sales**, and the same yearly measure governs the **8% income tax option** under section 24(A)(2)(b): that option is open only while gross sales for the year stay within the VAT threshold.

The tool shows both gauges, alerts on each, and says which one decides what.

The twelve-month total is recomputed as a **window**, not a running sum: it moves when a sale is added *and* when an old sale drops out of the back, so it can fall as well as rise, and a crossing can land on a day with no sale on it. The tool examines every day the window could have changed and reports the **first** day it stood above the line. A window that has since come back under does not undo the crossing, and the tool says so. Sales returns go in as negative amounts.

### What you get

- **Tier alerts at 70%, 85% and 95%** of the threshold (editable) on each gauge, with headroom in pesos — how much more you can sell inside the window before the line.
- **A pace projection**: recent complete months averaged and carried forward to say which month the twelve-month total crosses in, and whether the calendar year ends over. Relevant because section 236(G) also requires registration where there are *reasonable grounds to believe* the next twelve months will exceed the threshold. Labelled an average, never a forecast.
- **The crossing date** and the dates derived from it — VAT applies from, register by — each shown with the rule used and marked *check current BIR rules*.
- **An exposure estimate** on sales made while liable but unregistered: VAT computed both on top and VAT-inclusive. **The tax alone** — surcharge, interest and compromise penalties are not computed, and the tool says so twice.
- **A twelve-step shift-to-VAT checklist**, each step marked as resting on the Tax Code, on a named BIR form, or on nothing but good sense.
- **The last twelve calendar months** listed with the window total at the end of each.
- **CSV import and export**, recognising the column headings people actually use; a bad row produces a warning naming the line, not a refused file.
- **Any as-of date**: look back to see the position then, or forward — entries past the date are counted out and reported.

## Who it's for

Fast-growing **non-VAT** businesses in the Philippines: sole proprietors, self-employed professionals and small corporations registered for percentage tax rather than VAT, especially anyone on the 8% income tax option. The operators without a full-time accountant, where the person who would notice the threshold is the person running the business.

It is equally useful after a crossing: if the line went by six months ago, the tool says when, sizes the tax at stake, and lists what has to be done.

## The named rules it implements

| Rule the tool implements | Instrument |
| --- | --- |
| Mandatory VAT registration once gross sales or receipts for the past twelve months exceed the threshold, or where there are reasonable grounds to believe the next twelve months will | NIRC sec. 236(G) |
| The exemption for sales not exceeding the threshold, and the exempt transactions left out of the figure in their own right | NIRC sec. 109(1), incl. (BB) |
| Transitional input tax on beginning inventory for a person who becomes liable to VAT | NIRC sec. 111(A) |
| Input tax creditable only on a VAT invoice in the buyer's registered name and TIN | NIRC sec. 110 |
| Quarterly VAT return, due within twenty-five days after the close of the taxable quarter | NIRC sec. 114(A) · BIR Form 2550Q |
| VAT invoicing: the tax shown as a separate item, the seller's TIN and VAT-registered marking | NIRC secs. 113 and 237 · BIR Form 1906 |
| Percentage tax on a non-VAT seller, covering the period up to the day VAT starts | NIRC sec. 116 · BIR Form 2551Q |
| The 8% income tax option open only while gross sales for the year do not exceed the VAT threshold | NIRC sec. 24(A)(2)(b) |
| Updating registration information from non-VAT to VAT | BIR Form 1905 · Certificate of Registration, BIR Form 2303 |

Exactly ₱3,000,000 is **inside** the line, not over: section 109(1) exempts sales that "do not exceed" the threshold.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o p3m-vat-threshold-gross-receipts-monitor .
./p3m-vat-threshold-gross-receipts-monitor

# or run it straight from the source directory
go run .

# choose a different port or data file
./p3m-vat-threshold-gross-receipts-monitor -addr 127.0.0.1:8137 -data ~/sales.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./p3m-vat-threshold-gross-receipts-monitor-data.json` | Path to the local data file. |

Run the tests with `go test ./...`.

Start under **Settings** — your business name, and the threshold if it has changed — then type sales in under **Sales ledger** or import a CSV. An entry can be one invoice, one day's takings or one month's total, whichever your books are kept in; only the precision of the crossing date changes.

### CSV format

Six columns: `date`, `amount`, `class`, `reference`, `note`, `source`. Dates are `YYYY-MM-DD`. Amounts are pesos with an optional decimal part. `class` is `counted` (the default if blank) or `exempt`. Common alternative headings — `gross sales`, `gross receipts`, `total`, `invoice no`, `OR no`, `particulars`, `branch` — are recognised.

## Where your data is stored

In the single JSON file named by `-data`, holding your sales entries, your checklist ticks and your settings. The path is printed when the tool starts and shown in the interface. Back it up by copying that one file.

It is written with owner-only permissions, and written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had.

**Nothing leaves your machine.** The interface is embedded in the binary, the tool binds to the loopback address, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font, and no connection to the BIR or to anybody else.

All money is held as an integer number of **centavos** from end to end. No binary floating point touches a peso anywhere in this tool.

## Settings and their defaults

Every figure the tool computes with is editable, because every one of them is a rule that can be amended.

| Figure | Default | Basis |
| --- | --- | --- |
| Threshold | ₱3,000,000 | The VAT threshold in the NIRC as amended. Editable — it has been changed before. |
| VAT rate (used to size the exposure estimate) | 12% | The standard rate. |
| Alert tiers | 70%, 85%, 95% | **This tool's own convention.** No authority sets warning levels. |
| Months averaged for the pace projection | 3 complete months | **This tool's own convention.** |
| VAT applies from | First day of the month after the crossing | Derived; labelled *check current BIR rules*. |
| Register by | End of the month after the crossing month | Derived from a setting; labelled *check current BIR rules*. |
| Surcharge, interest, compromise penalty | **Not computed at all** | See below. |

## Scope and accuracy

This is a monitoring aid. **It is not tax advice, it is not a filing service, it submits nothing on your behalf, and it is connected to no government system.** It knows only what you typed in: a sale you did not enter cannot appear in the total, a sale on the wrong date stays on the wrong date, and a sale wrongly marked exempt is silently missing from the figure that matters.

Four places where the tool deliberately stops short:

- **It asserts no filing deadline as fact.** The timing mechanics around updating a registration have moved more than once and RDO practice varies. Rather than print a date that might be wrong, the tool derives a register-by date from a setting you control, shows the rule it used, and tells you on the face of the alert to confirm it with the BIR. The default — end of the month after the month of crossing — is a convention, not a quotation.
- **It computes no surcharge, interest or compromise penalty.** These turn on the amount, the period, the nature of the failure and a schedule that is revised. The tool estimates the *tax* on sales made while liable and unregistered and stops there. An estimate that looked like the full exposure would be worse than none.
- **It classifies nothing for you.** Whether a sale is VAT-exempt in its own right under another paragraph of section 109(1) is your call, not the tool's. The default is *counted*, because leaving a sale out of the threshold figure should be a deliberate act, and erring the generous way is exactly what produces the assessment this tool exists to prevent.
- **It does not separate branches.** The threshold is per taxpayer: everything under one TIN adds up. Entries carry an optional *source* field for tagging a branch or a channel, but the gauges total them.

The threshold, the rate and the derived dates can all be changed by law. **Confirm the current threshold, rate, filing mechanics and deadlines with the Bureau of Internal Revenue, your Revenue District Office, or your own accountant before acting on anything here** — particularly before concluding that you are safely inside the line.

MIT licensed.
