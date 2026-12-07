---
title: "Commands: init, new, send, paid, year and more"
description: "The ryczalt commands: init, new, add, send, sync, status, paid, void, year, ewid, forms, check, rules. What they print, when they refuse, exit codes, colours."
---

# Commands

Commands with `[-c CONFIG]` read the config file. Without `-c` it is the file in `$RYCZALT_CONFIG`, and when that is unset, `$XDG_CONFIG_HOME/ryczalt.conf` (by default `~/.config/ryczalt.conf`; a relative `XDG_CONFIG_HOME` is ignored). When the home directory is unknown and there is no `-c`, `RYCZALT_CONFIG` or `XDG_CONFIG_HOME`, the command exits with code 2 and says so, instead of looking in the current folder. [Configuration](configuration.md) describes the keys and [Invoice archive](archive.md) the folder layout.

The examples come from an archive with made-up data: seller Jan Kowalski (NIP 1234563218), buyer Beispiel GmbH in Bavaria, one invoice of 4000.00 EUR a month, ryczałt at 12%. In the examples it is 25 November 2026. In every command "today" is the date in Poland (Europe/Warsaw), whatever the time zone of the machine. Paths in the output are shortened to `/home/jan`.

`ryczalt -h`, or `ryczalt` alone, prints the list of commands.

## `ryczalt init [-c CONFIG] [ARCHIVE]`

Creates the config file, readable by its owner only. It does not overwrite an existing file. It writes the file where `-c` says, and without `-c` where the list above says.

`ARCHIVE` is the folder of `YYYY-MM` invoice folders. The default is `~/invoices`. It must be an absolute path or start with `~/`. A path that holds both `'` and `"` is refused, because the config has no way to write it. So is a path with a control character in it (a tab or a newline, say): the command exits with code 2 and writes nothing.

The NIP goes into the file if ksef-cli is installed (`ksef` on `PATH`) and `ksef config` reports a valid `nip=`. When it does, `init` says which file ksef-cli took it from. The fields `init` cannot know (`tax.business_start`, `tax.revenue_basis`, `zus.chorobowa`, `client.calendar`) stay empty, and `tax.rate` and `client.payment_days` get `12` and `7`. Commands refuse to work until you fill in the required keys.

The result of `ryczalt init ~/invoices` without ksef-cli:

```
[  OK  ] wrote /home/jan/.config/ryczalt.conf
  fill in, then run ryczalt status:
  - tax.nip
  - tax.business_start
  - tax.revenue_basis
  - zus.chorobowa
  - client.calendar
  - zus.ulga_until and zus.preferential_until, if you had them
```

When the NIP comes from ksef-cli, the first line is followed by

```
[ INFO ] nip taken from ksef-cli's /home/jan/.config/ksef.conf
```

and `tax.nip` is gone from the list to fill in.

A second call on the same file:

```
Error: /home/jan/.config/ryczalt.conf already exists, leaving it alone
```

## `ryczalt new [-c CONFIG] [--date DATE] [--number NUMBER] [MONTH]`

Prepares the invoice for a month of work as an `invoice.json` for [Invoify](https://github.com/al1abb/invoify). The file goes into the folder of the issue month (usually the month after the work) and is a copy of the previous invoice's `invoice.json`. You then import it into Invoify, check it and export the PDF.

`MONTH` is the month of work, for example `2026-10`. The default is last month.

- `--date DATE` - the issue date. The default is the first day of the next month, or today if that is later.
- `--number NUMBER` - the invoice number. The default is the previous invoice's number, with the `YYYY-MM` of its issue month replaced by the new invoice's issue month.

From the previous invoice `new` changes the number, the issue date, the due date, the sentence about the NBP rate with the PLN amount in the first item's description, and the sentence about the service period in the payment terms. It copies the rest unchanged. If one of those sentences is missing, it prints a warning. The service period sentence has the form `from DD Month YYYY to DD Month YYYY` (for example `from 01 November 2026 to 30 November 2026`). An Invoify draft has no field for the service date, so the other commands take the end of the work from the month of that sentence's "to" date (only when it is the issue month or one of the three before), and otherwise the last day of the month before the issue date. The due date is the issue date plus `client.payment_days`, moved according to `client.calendar`.

The result of `ryczalt new` on 2026-11-25:

```
[  OK  ] wrote /home/jan/invoices/2026-11/invoice.json
         invoice   FV-2026-11-001, issued Wed 2026-11-25, due Wed 2026-12-02
         work      2026-10-01 to 2026-10-31
         rate      4.3955 PLN per EUR, NBP table 212/A/NBP/2026 of 2026-10-30
         revenue   4000.00 EUR = 17 582.00 PLN
         to pay    by Fri 2026-11-20: ryczalt 2 110*, zus 2 757.34, total 4 867.34 PLN
[ INFO ] copied from 2026-10/invoice.json; review the notes in Invoify before exporting
```

It refuses when:

- the issue date falls before the work ends,
- the new draft would be counted by every other command as work for another month: it is issued more than three months after the work (for example `--date 2027-02-02 2026-10`), or the invoice `new` copies from has no service period sentence and the draft is issued in any month other than the one after the work. It writes nothing then. Issue within three months of the work, and keep the sentence in the payment terms,
- the archive cannot be read (for example two files with the same number differ), because it cannot then check that the number is free,
- an invoice with that number is already in the archive,
- it cannot derive the number from the previous invoice (give `--number`),
- there is no earlier `invoice.json` to start from,
- the previous invoice is in PLN (`new` only knows foreign-currency invoices so far),
- an `invoice.json` already exists in the target folder,
- the NBP rate is not published yet.

A draft that would be counted for another month, as `ryczalt new --date 2027-02-02 2026-10` would write it, is refused like this:

```
Error: a draft issued on 2027-02-02 would count as work for 2027-01, not 2026-10: the work is read from the period sentence in the payment terms, and only when the invoice is issued within 3 months of the work; issue it within 3 months of the work, and keep the sentence "from DD Month YYYY to DD Month YYYY" in the template's payment terms
```

`ryczalt new` a second time:

```
Error: invoice FV-2026-11-001 already exists (2026-11/invoice.json); give another --number
```

## `ryczalt add [-c CONFIG] [--month YYYY-MM] [--move|-m] [--yes|-y] FILE...`

Puts documents (the invoice PDF from Invoify, a contract, a receipt) into a month folder. By default it is the newest invoice's folder. `--move` or `-m` removes the originals once copied.

`--move` deletes, so it asks first: `move 2 files into 2026-11, deleting the originals? [y/N]`. The question goes to stderr, and the default is no. `--yes` or `-y` answers yes. Without a terminal (or with stdin from `/dev/null`, as cron gives it) the command refuses with exit code 2 and moves nothing. When you answer no, it copies nothing, prints `[ INFO ] nothing moved; without --move the files are copied` and exits with code 0. If a move fails part way, the files it already moved are listed first, each as `moved`, and then the error names the file that failed.

Copying keeps the modification time and checks the size. The month folder is created if it does not exist.

The result of `ryczalt add --month 2026-11 contract.pdf`:

```
[  OK  ] copied /home/jan/invoices/2026-11/contract.pdf
```

With `--move` the line says `moved` instead of `copied`:

```
[  OK  ] moved /home/jan/invoices/2026-11/contract.pdf
```

It refuses when:

- no files are given,
- a file is not a regular file,
- a file of that name already lies in the month folder. It never overwrites, and it checks all the files before it copies the first,
- two of the given files have the same name (`a/x.pdf` and `b/x.pdf`), so the second could not go into the folder. Nothing is copied or moved then,
- the archive has no invoice and `--month` is not given,
- `--month` does not look like `2026-12`,
- with `--move`, there is no terminal to ask on and no `--yes` (exit code 2).

The same command a second time:

```
Error: /home/jan/invoices/2026-11/contract.pdf already exists, leaving it alone
```

Two files with one name:

```
Error: a/x.pdf and b/x.pdf have the same name; add them one at a time
```

## `ryczalt send [-c CONFIG] [--yes|-y] [MONTH]`

Sends the invoice to KSeF through [ksef-cli](https://codeberg.org/piotrkrzysztof/ksef-cli). It needs ksef-cli newer than 0.8.0: an older one has no `ksef config` command, so `init` takes no NIP from it, and `send` refuses before it starts ksef-cli. When `ksef config` exits with an error, `send` shows what it printed and says that `send` needs a ksef-cli newer than 0.8.0. The reason is that an older ksef-cli also exits 0 without a UPO when KSeF took the invoice but the UPO could not be saved, and `send` would take that for a declined send. It runs `ksef convert --send --sale-date DATE invoice.json ksef-NUMBER.xml`, where `DATE` is the last day of the work. The FA(3) is saved beside it as `ksef-NUMBER.xml` and the UPO as `ksef-NUMBER.upo.xml`. ksef-cli asks before sending.

For an invoice in a foreign currency, `send` passes ksef-cli the NBP rate it counts revenue at (`--rate RATE`) and prints it on stderr. So the FA(3) carries the same rate as the invoice description and the revenue register. A PLN invoice gets no `--rate`.

It sends the one `invoice.json` without a KSeF number that was issued from 1 April 2026 on. `MONTH` names the month of work when several invoices wait. The ksef-cli program is `ksef` on `PATH`, or `bin=` from the `[ksef]` section. The `config=` key is passed to it as `KSEF_CONFIG`.

`send` reads ksef-cli's settings with `ksef config`. It warns on stderr when:

- ksef-cli has `env` set to anything but `prod`,
- ksef-cli has a non-empty `convert_options`: those options apply to this invoice too, and the warning names them.

`send` stops before anything is written when:

- it cannot find ksef-cli,
- `ksef config` exits with an error: `send` says what it printed, and only then adds that `send` needs a ksef-cli newer than 0.8.0,
- `ksef config` does not answer within 10 seconds (`ksef config did not answer in 10s`),
- `ksef config` prints no `env=` line (`ksef config printed no env=; refusing to send`). The environment is the one thing `send` must know before it lets ksef-cli go on.

ksef-cli warns about an invoice dated before today, and `ryczalt new --date` makes a draft dated today.

When ksef-cli returns:

- exit 0 and a UPO beside the invoice: sent. When `[r2]` has a `bucket`, `ryczalt sync` runs (without `--delete`), unless the archive holds a KSeF session key in clear text in a `.ksef/meta.json`. Then the upload to R2 is skipped with a warning, and the send to KSeF still stands. When the copy to R2 itself fails, `send` exits with code 1 and says first that the invoice was sent and its receipt saved, and that only the copy failed: `ryczalt sync` repeats it. The session-key case:

  ```
  [ WARN ] not uploading to R2: 2026-09/.ksef/meta.json: KSeF session key in clear text; delete aes_key_hex and aes_iv_hex
  ```
- exit 0 and no UPO: you declined at the prompt and nothing was sent. `send` ends without an error. The `ksef-NUMBER.xml` that ksef-cli wrote is left over: beside a draft that is renumbered or moved to another month folder afterwards, it would be counted as a second issued invoice and the revenue counted twice. So `send` asks `remove the prepared ksef-NUMBER.xml? [y/N]` (on stderr, default no). `--yes` or `-y` answers yes; ksef-cli asks its own question about sending either way. On yes it removes the file and says so in an `[ INFO ]` line; ksef-cli's own hint to send that file with `ksef send` does not apply then. On no, and without a terminal (or with stdin from `/dev/null`, as cron gives it), it keeps the file and says so in an `[ INFO ]` line. `ryczalt check` warns about the file until it is removed. A file that was there before this run is not asked about and stays. Running `ryczalt send` again offers the invoice again, from the current `invoice.json`.
- exit 0, but `send` cannot look for the UPO for a reason other than that it does not exist (a folder it may not read, say): it stops with that error and keeps the XML.
- any other exit: the send failed or its outcome is uncertain. `send` ends with an error, and ksef-cli printed above what happened and what to do. Running `ryczalt send` again is safe: KSeF refuses a second copy, and ksef-cli then fetches the UPO of the first. The `ksef-NUMBER.xml` that was written stays, so that the next `send` can send the same file.

When a `ksef-NUMBER.xml` with no UPO is already beside the draft, left from a send that did not finish, `send` says so before it runs ksef-cli. ksef-cli sends the same file again when the invoice has not changed, and KSeF then answers with the receipt if it already holds the invoice:

```
[ INFO ] ksef-FV-2026-11-001.xml is left from an earlier send that did not finish; ksef-cli sends the same file again when the invoice has not changed, and KSeF then answers with its receipt if it already holds the invoice
```

After a decline, the line that says what happened to the prepared XML is, without a terminal or after a no:

```
[ INFO ] kept the prepared ksef-FV-2026-11-001.xml; ryczalt check warns about it until it is removed
```

and after a yes:

```
[ INFO ] not sent: removed the prepared ksef-FV-2026-11-001.xml; ryczalt send writes it again
```

The result of `ryczalt send` when ksef-cli's config does not have `env=prod` (the default is `test`). What follows is ksef-cli's own output:

```
[ WARN ] ksef-cli is set to env=test: this goes to the KSeF test environment, not to the real one
[ INFO ] rate 4.3955 PLN per EUR, NBP table 212/A/NBP/2026 of 2026-10-30, as in the revenue register
```

It refuses when:

- `ksef-NUMBER.upo.xml` already lies beside the invoice (the invoice looks sent),
- no invoice waits to be sent, or, with `MONTH`, none for that month of work,
- several invoices wait and `MONTH` is not given (exit code 2),
- it cannot find ksef-cli, or `ksef config` fails, does not answer in time or prints no `env=` (see above).

With a non-empty `convert_options` there is one more line:

```
[ WARN ] ksef-cli has convert_options=--paid: they apply to this invoice too
```

When ksef-cli exits with 1:

```
Error: ksef: exit status 1; ksef-cli's lines above say what happened
```

`ryczalt send` after the invoice has gone:

```
Error: no invoice waiting to be sent (every invoice.json has a KSeF number)
```

`ryczalt send 2026-09` when no invoice for work in September waits:

```
Error: no invoice for work in 2026-09 is waiting to be sent
```

## `ryczalt sync [-c CONFIG] [--delete] [--dry-run] [--yes|-y]`

Pushes the archive to the `[r2]` bucket with `aws s3 sync`, with `profile=` and `endpoint=` from the config. It leaves out Syncthing's files (`.stfolder`, `.stignore`, `.stversions`, `*.sync-conflict-*`). It never pulls. The archive is the original and the bucket the copy. Before it uploads it looks through the `.ksef/meta.json` files in the whole archive (except what the upload leaves out) and refuses when one holds a KSeF session key in clear text (`aes_key_hex`), because it would send the key to the bucket. It does not read the invoices, so the backup does not depend on whether they can be read. Delete `aes_key_hex` and `aes_iv_hex` from that file.

- `--delete` also removes from the bucket what is gone from the archive. It asks first: `delete from the bucket the files that are not in the archive? [y/N]` (on stderr, default no). It does not ask with `--dry-run`, which deletes nothing.
- `--yes` or `-y` answers yes to that question.
- `--dry-run` shows what would be copied.

When you answer no to `--delete`, nothing is uploaded or deleted: the command prints `[ INFO ] nothing deleted` and exits with code 0. Without a terminal (or with stdin from `/dev/null`, as cron gives it) and without `--yes`, it refuses with exit code 2. `--delete` also refuses, with exit code 2, an archive that holds no `YYYY-MM` folder, `--dry-run` or not: an archive that is empty or on a disk that is not mounted would make the bucket match nothing and empty it.
It prints the number of files copied and their paths in the bucket, once `aws` has finished:

```
ryczalt sync
[  OK  ] R2 bucket my-invoices: 2 uploaded
  upload  2026-11/invoice.json
  upload  2026-11/ksef-FV-2026-11-001.xml
```

With `--dry-run` the first line starts with `[ INFO ] dry run,` and counts the files to upload. With `--delete` it also counts the files deleted. Errors come from `aws`, on stderr.

Without `bucket=` in `[r2]` the command refuses with exit code 2:

```
Error: no [r2] bucket in the config; sync has nowhere to go
```

With a session key in the archive:

```
Error: not uploading, a session key would go to R2 in clear text:
  2026-09/.ksef/meta.json: KSeF session key in clear text; delete aes_key_hex and aes_iv_hex
```

`--delete` without a terminal and without `--yes`:

```
Error: --delete asks before it deletes, and there is no terminal to ask on; run it from a terminal, or pass --yes
```

`--delete` on an archive with no month folder:

```
Error: the archive at /home/jan/invoices holds no YYYY-MM folder; refusing --delete, which would empty the bucket
```

## `ryczalt status [-c CONFIG] [--year YEAR] [--today DATE]`

Shows the year month by month: revenue from the invoices in PLN, ryczałt, contributions, the payment deadline and what still needs doing. `--year` picks a year other than the one of today's date; it must be four digits starting with `20`, as for `rules`. `--today` pretends it is another date and must not be empty.

The second line gives today's date, the ryczałt rate, the ZUS phase of the last month shown and whether the year's figures are official. The phase reads `ulga ZUS`, `preferential ZUS` or `full ZUS`, with `with chorobowa` when `zus.chorobowa` is `yes`. When that month is suspended it reads `suspended since YYYY-MM` instead. When the business has no month in the year up to today, `status` prints the header and then `No months of business in YEAR up to today.`

The `Ryczalt*` column is the amount in full, before the paid contributions are deducted. PIT-28 does the deducting. `Social` includes the Labour Fund and the Solidarity Fund (FP/FS).

```
ryczalt 2026
Wed 2026-11-25 | 12% ryczalt | full ZUS with chorobowa | rules official

Month    Invoice         Revenue PLN  Ryczalt*    Social  Health  Due             State
2026-01  FV-2026-02-001    16 852.40     2 022    456.18  498.35  Fri 2026-02-20  [  OK  ]
2026-02  FV-2026-03-001    16 893.20     2 028    456.18  498.35  Fri 2026-03-20  [  OK  ]
2026-03  FV-2026-04-001    17 132.80     2 055    456.18  498.35  Mon 2026-04-20  [  OK  ]
2026-04  FV-2026-05-001    17 014.80     2 042    456.18  830.58  Wed 2026-05-20  [  OK  ]
2026-05  FV-2026-06-001    16 928.80     2 032    456.18  830.58  Mon 2026-06-22  [  OK  ]
2026-06  FV-2026-07-001    17 156.00     2 058    456.18  830.58  Mon 2026-07-20  [  OK  ]
2026-07  FV-2026-08-001    17 238.80     2 069  1 926.76  830.58  Thu 2026-08-20  [  OK  ]
2026-08  FV-2026-09-001    17 331.20     2 080  1 926.76  830.58  Mon 2026-09-21  [  OK  ]
2026-09  FV-2026-10-001    17 491.20     2 099  1 926.76  830.58  Tue 2026-10-20  [  OK  ]
2026-10  FV-2026-11-001    17 582.00     2 110  1 926.76  830.58  Fri 2026-11-20  [ WARN ] late, 2026-11-24
2026-11  -                         -       n/a  1 926.76  830.58  Mon 2026-12-21  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   171 621.20 PLN revenue, health bracket 60k-300k

Next payment  Mon 2026-12-21, for 2026-11
  zus             2 757.34  social 1 788.29, health 830.58, FP/FS 138.47
  ryczalt                   not yet invoiced
  total           2 757.34  PLN
  revenue              n/a  Jan-Nov, for the ZUS DRA (block XI, field 13)

1 more note about the archive: ryczalt check
```

The `State` column says where the month stands:

| State | Meaning |
|-------|---------|
| `in progress` | the month is running (`in progress, zus paid` once the contributions are paid) |
| `[  OK  ]` | everything paid on time |
| `[ WARN ] late, DATE` | paid after the deadline, on `DATE` |
| `[ WARN ] due today` | the deadline is today |
| `due in N days` | the deadline is in N days, with `[ WARN ]` at 7 days or fewer (with `zus paid` once the contributions are paid) |
| `due tomorrow` | the deadline is tomorrow, with `[ WARN ]` (with `zus paid` once the contributions are paid) |
| `[ FAIL ] zus, ryczalt` | the deadline has passed and what is named is not paid |
| `[ FAIL ] no invoice; zus unpaid` | no invoice after its deadline and ZUS is not paid |
| `[ FAIL ] no invoice; due by DATE` | no invoice after the invoice deadline: the 15th of the next month, moved off a weekend or holiday (art. 106i ust. 1 of the VAT act) |
| `[ INFO ] not invoiced yet; due by DATE` | the month is over, there is no invoice yet, but the invoice deadline has not passed |
| `suspended` | a suspended month, nothing is due |

Below the table come the year's revenue with the health bracket, the next payment (or the overdue one, as `Overdue`) and notes about the archive. While no payment is recorded, `status` suggests `ryczalt paid --on-due`. The command exits with code 1 when any month shows `[ FAIL ]`. A month whose ryczałt comes to 0 owes none, and a suspended month with an invoice owes ryczałt only: the next payment shows no ZUS row for it.

The `revenue` row under the next payment is the revenue from 1 January to the end of the month paid for, without the months of a suspension. It is the figure the ZUS DRA asks for in block XI, field 13, so you can copy it there. It is the revenue itself, not reduced by the contributions: ZUS's guide asks for the "kwota przychodów osiągniętych", while the bracket of the ryczałt is worked out on the revenue less the social contributions (art. 81 ust. 2g). It reads `n/a` while an invoice of those months is not out yet, a missed invoice counts as 0, and the row is absent for a month carried over from last year.

Two warnings in the `rates` group concern invoices that do not fit the business months. `FV-1: revenue on 2026-01-31, before tax.business_start; not counted` means the revenue date falls before the business began, so the invoice is left out of the year. `FV-8: revenue in a suspended month (2026-08)` means the invoice is counted, although the month is suspended. `year` and `forms` print the same two. `ewid` keeps an invoice dated before the business began in the register and prints the first warning for it, so its total can be higher than the revenue of the year. A rate that NBP has not published is reported in the same group.

This is the same year before any payment was recorded and before the October invoice was issued:

```
ryczalt 2026
Wed 2026-11-25 | 12% ryczalt | full ZUS with chorobowa | rules official

Month    Invoice         Revenue PLN  Ryczalt*    Social  Health  Due             State
2026-01  FV-2026-02-001    16 852.40     2 022    456.18  498.35  Fri 2026-02-20  [ FAIL ] zus, ryczalt
2026-02  FV-2026-03-001    16 893.20     2 028    456.18  498.35  Fri 2026-03-20  [ FAIL ] zus, ryczalt
...
2026-10  -                         -       n/a  1 926.76  830.58  Fri 2026-11-20  [ FAIL ] no invoice; zus unpaid
2026-11  -                         -       n/a  1 926.76  830.58  Mon 2026-12-21  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   154 039.20 PLN revenue, health bracket 60k-300k

Overdue       Fri 2026-02-20, for 2026-01
  zus               954.53  social 456.18, health 498.35
  ryczalt         2 022.00  in full*
  total           2 976.53  PLN
  revenue        16 852.40  Jan, for the ZUS DRA (block XI, field 13)

[ INFO ] no payments recorded yet; if all were paid on time: ryczalt paid --on-due 2026-01..2026-10
```

From 1 January to 20 May the view of the current year also shows the months of last year that still have something open: unpaid ZUS or ryczałt, or a missing invoice. They come before the months of the current year and count towards the next payment and the exit code. The year's revenue and the hint to record payments cover the current year only. The 20 May deadline moves off a weekend or holiday, as in `ryczalt year`.

During the same time a `[ INFO ]` line before the notes lists what is left to settle for last year: PIT-28 (from 15 February to 30 April) and the health settlement (by 20 May). An item drops out after its deadline. The program does not know whether the return was filed or the settlement paid, so the line stays until then. It is absent when last year was suspended throughout.

`status --today 2027-01-10`. The health figure for 2027 is not published yet, hence `n/a` in the `Health` column:

```
ryczalt 2027
Sun 2027-01-10 | 12% ryczalt | full ZUS with chorobowa | rules unknown

Month    Invoice  Revenue PLN  Ryczalt*    Social  Health  Due             State
2026-11  -                  -       n/a  1 926.76  830.58  Mon 2026-12-21  [ FAIL ] no invoice; zus unpaid
2026-12  -                  -       n/a  1 926.76  830.58  Wed 2027-01-20  [ INFO ] not invoiced yet; due by 2027-01-15
2027-01  -                  -       n/a  2 052.15     n/a  Mon 2027-02-22  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   0.00 PLN revenue, health bracket up to 60k

Overdue       Mon 2026-12-21, for 2026-11
  zus             2 757.34  social 1 788.29, health 830.58, FP/FS 138.47
  ryczalt                   not yet invoiced
  total           2 757.34  PLN

[ INFO ] 2026 still to settle: PIT-28 between 2027-02-15 and 2027-04-30, health settlement by 2027-05-20 (ryczalt year)

1 more note about the archive: ryczalt check
```

## `ryczalt paid [-c CONFIG] [--on DATE | --on-due] PERIOD [KIND [AMOUNT]]`

```
ryczalt paid [-c CONFIG] --list [YEAR]
```

Records a payment for a month (`2026-10`) or a range of months (`2026-01..2026-10`) within one year. Payments go to a `payments.HOST.csv` file in the archive, in the folder of the year paid. The file is append-only.

`KIND` is `zus` (social, health and FP/FS at the amounts due), `social`, `health`, `fpfs` or `ryczalt`. Without `KIND` the program records `zus` and `ryczalt`, each at the amount due. For a month not yet invoiced it records ZUS only.

- By default the payment is dated today. `--on DATE` sets another date, `--on-due` each month's deadline.
- `AMOUNT` records a different amount, or a further payment (`1758`, `830.58` or `830,58`).
- `--list [YEAR]` shows the payments recorded in that year or for its months, with their ids. Without a year it takes the current one. The second record of one transfer, which is not counted, is listed too, with `(not counted)` after its kind.

`ryczalt paid 2025-12 social 456.18 --on 2026-01-20`:

```
[  OK  ] 20260120-59a00d  2025-12 social      456.18 PLN  paid 2026-01-20
[ INFO ] recorded in /home/jan/invoices/2026/payments.laptop.csv
```

`ryczalt paid --on-due 2026-01..2026-03`:

```
[  OK  ] 20260220-48ce0d  2026-01 social      456.18 PLN  paid 2026-02-20
[  OK  ] 20260220-721c4d  2026-01 health      498.35 PLN  paid 2026-02-20
[  OK  ] 20260220-47413c  2026-01 ryczalt   2 022.00 PLN  paid 2026-02-20
[  OK  ] 20260320-979fda  2026-02 social      456.18 PLN  paid 2026-03-20
...
```

When part of it is already recorded, `paid` leaves that as it is and says so. A further payment needs a `KIND` and an `AMOUNT`. `ryczalt paid 2026-10` once that month is recorded:

```
[ INFO ] already recorded, left as is: 2026-10 social, 2026-10 health, 2026-10 fpfs, 2026-10 ryczalt
Error: nothing new to record; a further payment needs a KIND and an AMOUNT
```

`ryczalt paid --list 2026`:

```
Id               Paid on     For      Kind          PLN
20260120-59a00d  2026-01-20  2025-12  social     456.18
20260120-3512ac  2026-01-20  2025-12  health     498.35
20260220-48ce0d  2026-02-20  2026-01  social     456.18
20260220-721c4d  2026-02-20  2026-01  health     498.35
20260220-47413c  2026-02-20  2026-01  ryczalt  2 022.00
...
```

It refuses when:

- `--on` and `--on-due` are given together, or the date is in the future: `--on` itself, or the deadline of a month that `--on-due` would record (a payment is recorded as made),
- a payments file in the archive cannot be read: it is named, and `paid` writes nothing until it is fixed (it would add to a file it cannot see; `--list` still works). The arguments are checked before the config is read, so wrong usage ends with exit 2 even when a file cannot be read,
- `--list` is given with `--on` or `--on-due` (`--list shows payments and records none, so it takes neither --on nor --on-due`, exit code 2),
- `PERIOD` is not a month or a range, or the range does not run forward within one year,
- the payment is dated before the month began,
- the month is not a month of business up to today,
- `AMOUNT` is given for `zus`, without a `KIND`, or for a range, or is not a number like `1758` or `830.58`,
- the amount due is not known yet. Give an `AMOUNT` then,
- everything is already recorded. There is nothing new to record.

`ryczalt paid 2026-11 ryczalt` when November is not invoiced yet:

```
Error: 2026-11 ryczalt: the amount due is not known yet; record it with: ryczalt paid 2026-11 ryczalt AMOUNT
```

Every command that reads the payments (`paid`, `status`, `year`, `forms`, `check`) warns, in the `payments` group, when:

- the same id is in two files (`payment id ID is in both FILE and FILE; counted once`),
- the same transfer was recorded on two machines under different ids: the same month, kind, amount and date in two files. It is counted once, and the warning names both ids and says that cancelling either leaves one (`only ID counts; if it was recorded twice, void either one and the other stays: ryczalt void ID or ryczalt void ID`). `ryczalt paid --list` shows both rows, and the one that is not counted has `(not counted)` after its kind,
- a file cannot be read (`FILE: ...; the whole file is left out until it is fixed`),
- a file looks like a Syncthing conflict copy (`FILE: looks like a sync conflict copy; merge it by hand and delete it`).

## `ryczalt void [-c CONFIG] ID...`

Cancels the payments with the given ids (from `ryczalt paid --list`). It deletes nothing: it appends a cancelling row. It takes the id of either row of one transfer recorded on two machines, also the one that is not counted: after cancelling either, one row is left and the warning is gone. It refuses when the payment does not exist or is already cancelled, and, as `paid` does, while a payments file cannot be read: the cancelling row goes into the same file, so it would not see what the file holds.

`ryczalt void` with an id from the list:

```
[  OK  ] voided 20261124-4590e7 (/home/jan/invoices/2026/payments.laptop.csv)
```

Cancelling the same payment again:

```
Error: no payment 20261124-4590e7 (or it is voided already)
```

## `ryczalt year [-c CONFIG] [--today DATE] [YEAR]`

The year's summary: the PIT-28 figures and the annual health contribution settlement. Until the end of May it takes last year, afterwards this one. It also accepts `--today DATE`. `year` and `forms` print their warnings in groups. `rates`: `no NBP rate yet for NUMBERS: their revenue is unknown, so revenue, tax and the settlements that depend on it show n/a`. `invoices`: `no invoice for Apr-Jul, and its deadline has passed: counted as a month without revenue`. `payments`: `nothing recorded for 2025-12: its ZUS, paid in January 2026, is deducted in 2026; record it, e.g. ryczalt paid 2025-12 social AMOUNT --on 2026-01-20 (and health)`, or, when no social or health contribution is recorded for the year at all, `no social or health contribution recorded as paid in 2026: nothing is deducted; record them, e.g. ryczalt paid 2026-01 social AMOUNT --on 2026-02-20 (and health)`. The `rates` group also carries the two warnings about invoices outside the business months described under `status`, and the `payments` group the payment warnings described under `paid`. Details and an example in [Year-end](year.md).

## `ryczalt ewid [-c CONFIG] [--csv | --jpk [--correction]] [YEAR]`

The year's revenue register as a table, a CSV file (`--csv`) or a JPK_EWP(4) file (`--jpk`). `--correction` works only with `--jpk`. `--jpk` needs a `[jpk]` section in the config. It refuses to write a file the schema would reject: a year with no revenue (`the register has no rows, and a JPK_EWP file needs at least one`, exit code 1), missing `[jpk]` data or NIP, a row with no document number, or a rate that is not one of the act's. The default year is as in `year`. With `--csv` or `--jpk` it writes nothing and exits with code 1 when the NBP rate of an invoice cannot be fetched, naming it; the table prints what it has, warns on stderr and exits with code 1. Details in [Year-end](year.md).

## `ryczalt forms [-c CONFIG] [--today DATE] [YEAR]`

What goes into PIT-28(28) and block XII of the ZUS DRA for April, field by field. The default year is as in `year`. It also accepts `--today DATE`. It refuses, with exit code 1, when the NBP rate of an invoice cannot be fetched. Details in [Year-end](year.md).

## `ryczalt check [-c CONFIG]`

Shows everything worth knowing about the archive beyond what `status` shows. The findings come in groups. A group prints `[ WARN ]` when it holds at least one warning and `[ INFO ]` when it holds only information.

Warnings:

- `security`: a KSeF session key in clear text in a `.ksef/meta.json`.
- `archive`: a Syncthing conflict copy in a month folder; a draft that differs from the XML sent to KSeF (the XML is used); a leftover `ksef-NUMBER.xml` with no UPO and no KSeF number, which counts as issued (only for an invoice issued from 1 April 2026, before that there is no receipt to fetch; if it was sent, fetch the receipt with `ksef status`; if it never was, delete the file); a file that cannot be read, skipped.
- `KSeF`: an invoice without a KSeF number in the archive (neither a UPO nor `.ksef/meta.json`).
- `drafts`: a draft whose work period sentence in the payment terms names another month than the one before the issue date. The sentence is used, so the work counts for that month, and the revenue can move to another month, even another year. A sentence copied from an earlier invoice does this silently, so `check` gives the file, what the sentence says and the month the work counts for.
- `invoicing`: an EU buyer identified by something other than a VAT number (in a draft too, also when there is no identifier at all; a VAT number typed without its country prefix, or malformed, is named separately), and an invoice issued after its deadline, the 15th of the month after the work.
- `payments`: the payment warnings described under `paid`.

Information only:

- `KSeF`: no UPO kept (the KSeF number comes from `.ksef/meta.json`), and an invoice that KSeF recorded as `Offline`, that is sent after its issue date.
- `archive`: an invoice issued by another NIP than yours, skipped; a file over 10 MB, skipped as not an invoice.
- `drafts`: a draft dated differently from the XML sent for it, and a work period sentence in the payment terms that was not used (it is dated more than three months before the invoice, or after it, or cannot be read), so the work is counted for the month before the issue date.

The checks of the issue deadline and of the buyer cover every invoice. The missing KSeF number is checked only for invoices issued from 1 April 2026. Until 31 December 2026 a taxpayer whose invoices issued outside KSeF stay at or under 10 000 zł a month may still issue outside it. The program does not know that and reports such invoices.

When ksef-cli is installed (`ksef` on `PATH`, or `bin=` from the `[ksef]` section), `check` ends by running `ksef selfcheck`. That logs in to KSeF with your token, so a token KSeF no longer accepts shows up here and not when you send the next invoice. Without ksef-cli this step is left out. A `bin=` that names no program is an error.

It exits with code 1 when any group is a warning and not just information, or when `ksef selfcheck` fails.

```
ryczalt check
/home/jan/invoices | 10 invoices | 36 payments

[ WARN ] archive
         2026-11/ksef-FV-2026-11-001.sync-conflict-20261201-101010-ABCDEFG.xml: looks like a sync conflict copy; compare it with the original and delete it
[ WARN ] invoicing
         FV-2026-10-001: the EU buyer is identified by DE HRB 12345 and not by a VAT number. The revenue register needs the buyer's tax identifier, and for services to a business in the EU that is its VAT number.
         FV-2026-11-001: issued 2026-11-25, after the deadline 2026-11-16 (art. 106i ust. 1 ustawy o VAT)
[ WARN ] drafts
         2026-12/invoice.json: the payment terms say "from 01 October 2026 to 31 October 2026", so the work counts for 2026-10 and not for 2026-11, the month before the invoice date 2026-12-01; if the sentence is left over from an earlier invoice, correct it
```

A VAT number without a country prefix, or with one and a malformed rest, reads like this:

```
FV-2026-10-001: the EU buyer's VAT number "123456789" is not a valid VAT number (two letters of the country, then 1 to 12 letters or digits), so it is not read as one and the buyer is identified by nothing (BrakID). Write it with the prefix of the country, like DE123456789.
```

## `ryczalt rules [YEAR]`

Prints the figures a year's contributions are computed from, with their source and status (official, forecast, not published yet), and the monthly contributions that follow from them. `YEAR` is four digits starting with `20`, by default the current year. It does not read the config. [How it calculates](rules.md) explains what each figure is for.

```
Rules for 2026, in PLN
  minimum wage                           4 806.00  official  https://www.zus.pl/baza-wiedzy/skladki-wskazniki-odsetki/skladki/wysokosc-skladek-na-ubezpieczenia-spoleczne
  forecast average wage                  9 420.00  official  https://www.zus.pl/baza-wiedzy/skladki-wskazniki-odsetki/skladki/wysokosc-skladek-na-ubezpieczenia-spoleczne
  average wage, Q4 of the year before    9 228.64  official  https://www.biznes.gov.pl/pl/portal/001052

Monthly contributions
  health, yearly revenue up to 60 000      498.35
  health, up to 300 000                    830.58
  health, above 300 000                  1 495.04
  social, preferential                     456.18  420.86 without chorobowa
  social, full                           1 788.29  1 649.82 without chorobowa
  FP/FS, full phase only                   138.47
```

## `ryczalt version`

Prints the program's version. It also works as `ryczalt --version` and `ryczalt -v`.

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | success |
| 1 | an error, or a report with something to fix (`status`, `check`, and `ewid` when an invoice is left out for want of an NBP rate) |
| 2 | wrong use: an unknown command, a bad argument or flag, an error in the config |
| 3 | the config describes a setup that is not supported, e.g. `form=liniowy`, and nothing else in the config is wrong (with any other error in it the code is 2) |

An unknown command:

```
Error: unknown subcommand "frobnicate" - run ryczalt -h for the list
```

Colours appear only in a terminal. A `NO_COLOR` variable with a non-empty value switches them off, and so does `TERM=dumb`. Redirected output never has colours.
