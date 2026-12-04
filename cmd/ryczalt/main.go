// Command ryczalt is the command line of the ryczalt tool for Polish sole traders. It parses
// arguments, calls the packages under internal/ and prints what they return. The tax rules, the
// archive and the NBP rates live in those packages, not here.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
)

// version is "dev" unless the release build sets it with -ldflags "-X main.version=...".
var version = "dev"

// clock is the one place the program asks for the time of day; tests replace it.
var clock = time.Now

// todayWarsaw is the calendar day in Poland, as UTC midnight.
func todayWarsaw() time.Time { return calendar.WarsawDay(clock()) }

const usage = `Usage: ryczalt init [-c CONFIG] [ARCHIVE]
       ryczalt new [-c CONFIG] [--date DATE] [--number NUMBER] [MONTH]
       ryczalt add [-c CONFIG] [--month YYYY-MM] [--move|-m] [--yes|-y] FILE...
       ryczalt send [-c CONFIG] [--yes|-y] [MONTH]
       ryczalt sync [-c CONFIG] [--delete] [--dry-run] [--yes|-y]
       ryczalt status [-c CONFIG] [--year YEAR] [--today DATE]
       ryczalt paid [-c CONFIG] [--on DATE | --on-due] PERIOD [KIND [AMOUNT]]
       ryczalt paid [-c CONFIG] --list [YEAR]
       ryczalt void [-c CONFIG] ID...
       ryczalt year [-c CONFIG] [--today DATE] [YEAR]
       ryczalt ewid [-c CONFIG] [--csv | --jpk [--correction]] [YEAR]
       ryczalt forms [-c CONFIG] [--today DATE] [YEAR]
       ryczalt check [-c CONFIG]
       ryczalt rules [YEAR]
       ryczalt version
       ryczalt -h

Subcommands:
  init        Write a starter config to $RYCZALT_CONFIG, else
              $XDG_CONFIG_HOME/ryczalt.conf (default ~/.config/ryczalt.conf),
              never overwriting one. ARCHIVE is the folder of YYYY-MM
              invoice folders (default ~/invoices). The NIP is taken from
              ksef config when ksef-cli is installed and has one.
  new         Prepare the invoice for a month of work (default last month)
              as an Invoify invoice.json in the folder of the issue month,
              copied from the previous one: number, dates, work period, the NBP
              rate the PIT act asks for and the PLN amount filled in. Import it
              into Invoify, check it, export the PDF. Shows what the month
              will cost. Refuses when NBP has no rate yet. The work period goes into the payment terms; with no
              such sentence in the invoice it copies, it refuses a date that
              would make every other command count the work for another month.
  add         Put documents (the invoice PDF from Invoify, a contract, a
              receipt) into a month folder, by default the newest invoice's.
              --move removes the originals once copied, after asking (--yes
              answers yes). Never overwrites, and refuses two files of one name.
  send        Send a month's invoice to KSeF with ksef-cli, newer than 0.8.0
              (default: the one invoice.json not yet sent), keeping the FA(3)
              and its UPO in the month folder; ksef-cli asks before sending.
              When you decline, it asks before it removes the prepared XML.
              Then sync when [r2] has a bucket; that is skipped with a warning
              while a session key sits in clear text in the archive. Warns when
              ksef-cli is not set to env=prod or has convert_options. --yes
              answers yes to the question.
  sync        Push the archive to the [r2] bucket with the aws CLI. Never
              pulls; --delete also removes from R2 what the archive lost, after
              asking (--yes answers yes; --dry-run asks nothing), and refuses
              an archive with no YYYY-MM folder.
              Refuses while a .ksef/meta.json holds a session key in clear text.
  status      Month by month for the year: revenue from the invoices in the
              archive (in PLN at the NBP rate the PIT act requires), ryczalt,
              social and health contributions, the payment deadline and what
              still needs doing. Until 20 May it also lists the months of
              last year that are still open. Exits 1 when something is
              overdue or an invoice is missing after its deadline.
  paid        Record a payment for a month (2026-10) or a range of months
              (2026-01..2026-10): KIND is zus, social, health, fpfs or
              ryczalt, by default zus and ryczalt at the amounts due. Paid
              today unless --on DATE, or --on-due for each month's deadline.
              AMOUNT records a different amount, or a further payment.
              --list shows a year's payments with their ids. Refuses a date
              in the future, and while a payments file cannot be read.
  void        Cancel recorded payments by id; nothing is deleted. Refuses
              while a payments file cannot be read.
  year        The year settled: PIT-28 figures (revenue, the social and half
              the health contributions paid that year, ryczalt, advances,
              what is left to pay or comes back) and the annual health
              settlement.
  ewid        The year's revenue register (ewidencja przychodów): a table, or
              --csv with the register's 17 columns, or --jpk for the JPK_EWP(4)
              file sent with PIT-28 (needs [jpk] in the config). --csv and
              --jpk write nothing while an invoice has no NBP rate.
  forms       What goes into PIT-28(28) and block XII of the ZUS DRA for April,
              field by field, from the year's figures. Refuses while an
              invoice has no NBP rate.
  check       Everything worth knowing about the archive, beyond what status
              shows: drafts that differ from what was sent, invoices without
              a KSeF number or a UPO, invoices issued late, EU buyers without
              a VAT number, files skipped, Syncthing conflict copies, session
              keys left in clear text.
              With ksef-cli installed it ends with ksef selfcheck.
              Exits 1 when any of it is a warning or the selfcheck fails.
  rules       The figures a year's contributions are computed from, with
              their source and whether they are official, a forecast or not
              published yet, and the monthly health and social contributions
              that follow from them. YEAR defaults to this year.
  version     Print version.
`

// exitError carries the exit code a failure should end the program with:
// 2 for usage and config errors, 3 for an unsupported setup.
type exitError struct {
	code int
	err  error
}

func (e exitError) Error() string { return e.err.Error() }

func (e exitError) Unwrap() error { return e.err }

// usagef is a usage or config error: the program exits 2 on it.
func usagef(format string, a ...any) error { return exitError{2, fmt.Errorf(format, a...)} }

// command is a subcommand of ryczalt: the name it is called by and the function
// that runs it with the arguments after the name.
type command struct {
	name string
	run  func(args []string) error
}

// commands are the subcommands main dispatches to, in the order of the usage text.
var commands = []command{
	{"init", cmdInit},
	{"new", cmdNew},
	{"add", cmdAdd},
	{"send", cmdSend},
	{"sync", cmdSync},
	{"status", cmdStatus},
	{"paid", cmdPaid},
	{"void", cmdVoid},
	{"year", cmdYear},
	{"ewid", cmdEwid},
	{"forms", cmdForms},
	{"check", cmdCheck},
	{"rules", cmdRules},
	{"version", cmdVersion},
}

// cmdVersion prints the version.
func cmdVersion([]string) error {
	fmt.Println(version)

	return nil
}

func main() {
	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" {
		fmt.Print(usage)
		return
	}

	cmd := os.Args[1]
	if cmd == "--version" || cmd == "-v" {
		cmd = "version"
	}

	i := slices.IndexFunc(commands, func(c command) bool { return c.name == cmd })
	if i < 0 {
		fmt.Fprintf(os.Stderr, "%s unknown subcommand %q - run ryczalt -h for the list\n",
			paint(os.Stderr, red, "Error:"), cmd)
		os.Exit(2)
	}

	err := commands[i].run(os.Args[2:])

	var exit exitError
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errFailed):
		os.Exit(1)
	case errors.As(err, &exit):
		fmt.Fprintln(os.Stderr, paint(os.Stderr, red, "Error:"), err)
		os.Exit(exit.code)
	default:
		fmt.Fprintln(os.Stderr, paint(os.Stderr, red, "Error:"), err)
		os.Exit(1)
	}
}

// errFailed makes main exit 1 without printing anything more: the report
// already says what failed.
var errFailed = errors.New("something needs attention")
