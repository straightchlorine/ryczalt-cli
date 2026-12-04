---
title: "About ryczalt-cli, its limits and license"
description: "What ryczalt-cli does not do, how the code is laid out and how to run the tests, including the JPK_EWP check with xmllint. MIT license, author and repository."
---

# About

## What the tool does not do

- It handles one setup: ryczałt od przychodów ewidencjonowanych, VAT-exempt
  under art. 113, monthly payments. It refuses other settings in `tax.form`,
  `tax.payment` and `tax.vat_status` when it loads the configuration.
- It knows one ryczałt rate at a time, set in `tax.rate`.
- It files nothing. PIT-28, the JPK_EWP file and the DRA are prepared from its
  figures and filed by you through the official portals. It submits only
  invoices to KSeF, through ksef-cli.
- It makes no transfers. `ryczalt paid` only records a payment.
- It does not create the invoice PDF. Invoify does that, and `ryczalt new`
  prepares the `invoice.json` for it.
- `ryczalt new` works only for foreign-currency invoices. It copies the
  previous invoice, so you prepare the first one yourself.
- It does not support correction or advance invoices. Such an invoice in the
  archive stops the program with an error.
- It is not tax advice. The program does not decide legal questions, e.g. the
  choice of `revenue_basis` or of the rate. The contribution figures must be
  updated every year, and each value has its source in the program
  (`ryczalt rules`).

## Development

The commands are in `cmd/ryczalt/`, one file per command, as a `main` package.
The rest is in `internal/`. The code uses only the Go standard library.

- `money`: amounts in grosze with how sure they are, rounding and PLN text.
- `calendar`: public holidays, working days and moving a deadline off days off.
- `finding`: a warning or a note about the books, as a value, with no printing.
- `rules`: the yearly figures with their sources, the contribution rates, the
  ryczałt rates and the health brackets.
- `config`: reads `ryczalt.conf` into one value.
- `archive`: the invoice folders on disk, read into invoices, the findings
  about them and the next `invoice.json`.
- `payments`: the payments ledger: reading it, appending to it, voiding rows.
- `nbp`: the NBP table A rates, with a cache.
- `tax`: months and years computed from invoices and payments, and what
  `status`, `year` and `forms` show of them. It does no I/O.
- `register`: the revenue register: its rows, as CSV and as a JPK_EWP(4) file.
- `archivetest`: builders of invoice archives for tests.

Imports run one way: `money`, `calendar` and `finding` import none of the
others; `rules`, `config`, `archive`, `payments` and `nbp` use only those three
(`config` also `rules`); `tax` uses all of these, `register` uses `tax`, and
the commands use everything.

```bash
go test ./...
```

The JPK_EWP test in `internal/register` checks the file against the official MF
schema from its `testdata/` with `xmllint`. Without `xmllint` that part of the
test is skipped.

## License

MIT License. See [LICENSE](https://codeberg.org/piotrkrzysztof/ryczalt-cli/src/branch/main/LICENSE) for details.

## Author

Piotr Krzysztof Lis, [piotrkrzysztof.dev](https://piotrkrzysztof.dev). The source code is on [Codeberg](https://codeberg.org/piotrkrzysztof/ryczalt-cli), with a mirror on [GitHub](https://github.com/straightchlorine/ryczalt-cli).
