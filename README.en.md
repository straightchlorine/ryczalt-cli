<h1 align="center">ryczalt-cli</h1>

<div align="center">

[Documentation](https://ryczalt.piotrkrzysztof.dev/en/) &middot; [Dokumentacja (PL)](https://ryczalt.piotrkrzysztof.dev) &middot; [Polski](README.md) &middot; [Codeberg](https://codeberg.org/piotrkrzysztof/ryczalt-cli) &middot; [GitHub](https://github.com/straightchlorine/ryczalt-cli)

Ryczałt, ZUS and payment deadlines for Polish sole traders, from the command line.

</div>

<p align="center">
  <img src="docs/status.png"
       alt="Terminal: ryczalt status shows 2026 month by month: invoice, revenue in PLN, ryczałt, ZUS contributions, due date and state, then the next payment, 1286.76 PLN by 20 January 2027."
       width="800">
</p>

<p align="center"><sub>Made-up data.</sub></p>

`ryczalt` reads an invoice archive (one `YYYY-MM` folder per month) and shows,
month by month, revenue, ryczałt, ZUS contributions and payment deadlines. It
records payments, prepares the next invoice, sends it to KSeF through
[ksef-cli](https://codeberg.org/piotrkrzysztof/ksef-cli), and at the end of the
year gives the figures for PIT-28 and the annual health contribution settlement.

## Features

- Converts foreign-currency revenue at the NBP rate from the last business day
  before the revenue date (art. 11a of the PIT act)
- Works out ryczałt cumulatively from 1 January, social contributions by phase
  (ulga na start, preferential, full) and the health contribution by bracket
- Moves deadlines that fall on a weekend or holiday, with Polish and German
  holiday calendars
- Records payments (`ryczalt paid`) and shows what is paid and what is overdue
- Prepares next month's invoice as an [Invoify](https://github.com/al1abb/invoify)
  file, copied from the previous one
- Sends the invoice to KSeF through [ksef-cli](https://codeberg.org/piotrkrzysztof/ksef-cli) and copies
  the archive to R2 or another S3 bucket
- Gives the PIT-28 figures and estimates the annual health settlement, also field
  by field for PIT-28 and block XII of the DRA (`ryczalt forms`)
- Handles a suspended business (zawieszenie)
- Warns when the year's revenue nears a health bracket line
- Keeps the revenue register: a table, CSV, or a JPK_EWP(4) file; the
  program's tests check it against the official MF schema
- Checks the archive (`ryczalt check`): missing KSeF numbers, invoices issued
  late, EU buyers identified by something other than a VAT number

## Getting started

Go 1.26 or newer is required.

```bash
go install codeberg.org/piotrkrzysztof/ryczalt-cli/cmd/ryczalt@latest

ryczalt init ~/invoices    # writes ~/.config/ryczalt.conf (NIP from ksef-cli)
$EDITOR ~/.config/ryczalt.conf
ryczalt status             # this year, month by month
ryczalt year               # PIT-28 and the annual health settlement
```

Every month:

```bash
ryczalt new                         # last month's invoice (invoice.json)
#  Invoify: import, check, export the PDF
ryczalt add -m ~/Downloads/INV.pdf  # the PDF into the month folder
ryczalt send                        # to KSeF through ksef-cli, then a copy to R2
ryczalt paid 2026-11                # once ZUS and ryczałt are paid
```

At the end of the year:

<p align="center">
  <img src="docs/year.png"
       alt="Terminal: ryczalt year gives the PIT-28 figures for 2026, with an estimated refund of 762 PLN, and an estimate of the annual health settlement, 996.66 PLN to pay by 20 May."
       width="800">
</p>

<p align="center"><sub>Made-up data.</sub></p>

## Who is it for?

This version handles one setup: ryczałt od przychodów ewidencjonowanych,
VAT-exempt under art. 113, monthly payments.

The year's contribution figures are built in, each with its source. Every year
needs an update in January, when GUS and ZUS publish the new values.

---

<div align="center">

Bogu samemu - cześć i chwała na wieki wieków.

</div>
