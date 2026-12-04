---
title: "Invoice archive: folder layout and files"
description: "How to lay out the invoice archive for ryczalt: a YYYY-MM folder per month, the invoice.json, FA(3) and UPO files it reads, what it writes and never overwrites."
---

# Invoice archive

The archive is a plain folder on disk, set by the `archive` key in the
[configuration](configuration.md). The program reads invoices from it and
writes a few files into it. There is no database.

## Folder layout

Each month has its own folder named `YYYY-MM`, e.g. `2026-11`. The program
skips folders with other names. A month folder may be a symbolic link to
another place.

`ryczalt new` writes the invoice into the folder of the issue month, and
`ryczalt add` by default puts files into the issue-month folder of the newest
invoice. When reading the archive, the program takes the dates from the
invoice itself, not from the folder name.

```
~/invoices/
|-- 2026-10/
|   |-- invoice.json
|   |-- ksef-FV-2026-10.xml
|   |-- ksef-FV-2026-10.upo.xml
|   `-- FV-2026-10.pdf
|-- 2026-11/
|   `-- invoice.json
`-- 2026/
    `-- payments.laptop.csv
```

A folder with a year only, such as `2026`, holds the payments of that year.

## What the program reads

In a month folder it reads only `*.xml` files, `invoice.json` and
`.ksef/meta.json`. Everything else (PDFs, contracts, receipts) is none of its
business. Files larger than 10 MB are skipped.

| File                    | Where from and what the program takes |
|-------------------------|---------------------------------------|
| `invoice.json`          | An Invoify export, directly in the month folder only. The number, issue date, currency and amount. The buyer's identifier from the receiver's custom fields, read the way ksef-cli reads them: `NIP`, an EU VAT number (`NrVatUE`, `VAT UE`, `VAT-UE`, `VAT ID`, `VAT`), or another identifier (`NrID`) with the country from `KodKraju` or from the receiver's country. A draft has no field for the service date, so the end of the service is the last day of the month named by the "to" date of the sentence "from DD Month YYYY to DD Month YYYY" in the payment terms (`ryczalt new` writes it). The sentence is typed by hand, so only its month counts, and only when it is the issue month or one of the three months before it. The day in the sentence does not matter, not even one that does not exist, like 31 November. Without such a sentence, or when it does not parse or names a month outside that range (`ryczalt check` reports that), the end of the service is the last day of the month before the issue date. When the sentence is used but names another month than the one before the issue date, `ryczalt check` warns: a sentence copied from an earlier invoice moves the revenue silently, even into another year. |
| `*.xml` with a `Faktura` element | An FA(3) invoice, in the month folder or in a subfolder. The number (`P_2`), issue date (`P_1`), end of the service (`P_6_Do`, then `P_6`, then `P_1`), currency, amount (`P_15`), the seller's NIP and the buyer's identifier. |
| `*.xml` with a `Potwierdzenie` element | A UPO from KSeF. The invoice number, the KSeF number and the sending mode (`Online` or `Offline`). |
| `.ksef/meta.json`       | An older layout: the invoice number and the KSeF number. When there is also a UPO, the UPO wins. |

### What follows from this

- A KSeF number from a UPO or from `.ksef/meta.json` means the invoice went to
  KSeF. `ryczalt send` submits only `invoice.json` drafts without such a
  number. `ryczalt check` reports an invoice without a number if it was issued
  on or after 1 April 2026.
- When the same invoice exists as `invoice.json` and as FA(3), the program
  calculates from the XML. If the amount, currency or period differ,
  `ryczalt status` warns. A different issue date on the draft alone is only a
  note in `ryczalt check`.
- The exception: the `ksef-NUMBER.xml` that `ryczalt send` wrote beside the
  draft before ksef-cli asked is not an issued invoice yet. As long as the
  invoice has no KSeF number (no UPO, no entry in `.ksef/meta.json`), the draft
  is the record, also one corrected after declining, and there is no warning
  about a difference.
- A `ksef-*.xml` with no KSeF number, with no draft of the same number beside
  it (no draft, or a draft with another number), is counted as issued, and
  `ryczalt status` warns that it has no UPO. If the invoice went to KSeF, fetch
  the UPO with `ksef status SESSION FILE.upo.xml`. If it never did, delete the
  XML.
- The same invoice in two files of the same kind (two `invoice.json` or two XML) with identical data counts once. If the data
  differ, the program stops with an error.
- An invoice issued by a NIP other than `tax.nip` is not revenue and is skipped,
  e.g. a purchase invoice pulled from KSeF.
- An FA(3) invoice of a kind other than plain (`RodzajFaktury` not `VAT`) or
  with a VAT amount above zero stops the program with an error. Corrections and
  advance invoices are not supported yet.
- An XML file the program cannot read is skipped with a warning.
- A file whose name contains `.sync-conflict-` (a Syncthing conflict copy, e.g. `ksef-FV-2026-11.sync-conflict-20261201-101010-ABCDEFG.xml`) is not read as an invoice. `ryczalt check` reports each such copy: compare it with the original and delete it.
- A KSeF session key stored in clear text in `.ksef/meta.json` (`aes_key_hex`)
  is reported by `ryczalt check`. While such a file is in the archive, `ryczalt sync` refuses, and the upload to R2 after `ryczalt send` is skipped with a warning.

## What the program writes

| Command         | What is created                                                      |
|-----------------|----------------------------------------------------------------------|
| `ryczalt new`   | `YYYY-MM/invoice.json` in the issue-month folder: a copy of the previous invoice with the new number, dates, NBP rate and PLN amount. It creates the folder if missing. |
| `ryczalt add`   | Copies of the given files in the month folder (`--month` or the default). With `--move` the program removes the originals afterwards, after asking (or with `--yes`). |
| `ryczalt send`  | Runs `ksef convert --send` on `invoice.json`. Next to it ksef-cli writes `ksef-NUMBER.xml` (before it asks, so after a decline `send` asks whether to remove it) and, once sent, `ksef-NUMBER.upo.xml`. In `NUMBER`, characters other than `A-Z`, `a-z`, `0-9`, `.`, `_` and `-` become `-`. |
| `ryczalt paid`, `ryczalt void` | Rows in `YYYY/payments.HOSTNAME.csv`, where `YYYY` is the year of the payment date (for `void`, the year it is cancelled). |
| `ryczalt sync`  | Nothing in the archive. It pushes the archive to the `[r2]` bucket, skipping Syncthing files (`.stfolder`, `.stignore`, `.stversions`, conflict copies). |

`ryczalt init` writes only the configuration file, nothing in the archive. The
program keeps NBP rates outside the archive, in `$XDG_CACHE_HOME/ryczalt` or
`~/.cache/ryczalt`. When neither `XDG_CACHE_HOME` nor the home directory is known, an invoice in a foreign currency stops with an error instead of writing into the current folder; invoices in PLN do not need that folder.

### The payments file

A `payments.HOSTNAME.csv` file has a header and one row per payment:

```
id,paid_on,period,kind,amount,note
20261105-a1b2c3,2026-11-05,2026-10,ryczalt,1000.00,
```

- `period` is the month the payment is for.
- `kind` is `social`, `health`, `fpfs` or `ryczalt`. A `void` row cancels the
  payment whose id is in the last column.
- Each computer writes to its own file, so that a sync tool (e.g. Syncthing)
  never sees two machines writing the same file.
- A file with a wrong header or row is skipped as a whole, with a warning. A
  `payments.*` file with another name, such as a sync conflict copy, is skipped
  and the program asks you to merge it by hand. `ryczalt paid` and
  `ryczalt void` refuse to write anything while a file cannot be read, and name it.
- Two rows with the same id count once. Two rows in different files with the
  same month, kind, amount and payment date but different ids (the same transfer
  recorded on two machines) also count once, with a warning that names both ids
  and files: void one of them.

## What the program never overwrites

- `ryczalt new`, `ryczalt add` and `ryczalt init` refuse when the target file
  already exists.
- `ryczalt add` checks all the files before copying, so an error does not leave
  the work half done. It also refuses when two of the given files have the same name. It keeps the modification time.
- `ryczalt send` refuses when `ksef-NUMBER.upo.xml` already exists.
- Payments are never edited or deleted. A mistake is cancelled by
  `ryczalt void`, which appends a row.
- `ryczalt sync` never pulls anything from R2. It deletes there only with
  `--delete`, and asks first.

The commands are described on the [Commands](commands.md) page.
