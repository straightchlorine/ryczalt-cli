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

// subcommands is the list of the global help, under the synopsis block built from helps.
const subcommands = `
Subcommands:
  init        Write a starter config to $RYCZALT_CONFIG, else
              $XDG_CONFIG_HOME/ryczalt.conf (default ~/.config/ryczalt.conf),
              never overwriting one. ARCHIVE is the folder of YYYY-MM
              invoice folders (default ~/invoices).
  new         Prepare the invoice.json for a month of work (default: last
              month) as Invoify input, copied from the previous one, with the
              dates, the NBP rate and the PLN amount filled in. Refuses when
              NBP has no rate yet.
  add         Put documents (the invoice PDF from Invoify, a contract, a
              receipt) into a month folder, by default the newest invoice's.
              --move removes the originals once copied, after asking (--yes
              answers yes). Never overwrites, and refuses two files of one name.
  send        Send a month's invoice to KSeF with ksef-cli (newer than 0.8.0)
              and keep the FA(3) and its UPO in the month folder; default: the
              one invoice not yet sent. Then sync when [r2] has a bucket. Asks
              before removing the prepared XML after you decline (--yes
              answers yes).
  sync        Push the archive to the [r2] bucket with the aws CLI; never
              pulls. --delete also removes from R2 what the archive lost,
              after asking (--yes answers yes), and refuses an archive with
              no YYYY-MM folder. --dry-run only shows what would happen.
              Refuses while a .ksef/meta.json holds a session key in clear text.
  status      Month by month for the year: revenue from the invoices in the
              archive (in PLN at the NBP rate the PIT act requires), ryczalt,
              social and health contributions, the payment deadline and what
              still needs doing. Until 20 May it also lists the months of
              last year that are still open. Exits 1 when something is
              overdue or an invoice is missing after its deadline.
  paid        Record a payment for a month (2026-10) or a range of months
              (2026-01..2026-10), today or --on DATE, or --on-due at each
              deadline. By default zus and ryczalt at the amounts due; for
              KIND and AMOUNT see ryczalt paid -h. --list shows a year's
              payments with their ids.
  void        Cancel recorded payments by id; nothing is deleted. Refuses
              while a payments file cannot be read.
  year        The year settled: PIT-28 figures (revenue, the social and half
              the health contributions paid that year, ryczalt, advances,
              what is left to pay or comes back) and the annual health
              settlement. YEAR defaults to last year until 31 May, then this
              year.
  ewid        The year's revenue register (ewidencja przychodów): a table, or
              --csv with the register's 17 columns, or --jpk for the JPK_EWP(4)
              file sent with PIT-28 (needs [jpk] in the config). --csv and
              --jpk write nothing while an invoice has no NBP rate. YEAR
              defaults to last year until 31 May, then this year.
  forms       What goes into PIT-28(28) and block XII of the ZUS DRA for April,
              field by field, from the year's figures. Refuses while an
              invoice has no NBP rate. YEAR defaults to last year until 31
              May, then this year.
  check       Everything worth knowing about the archive, beyond what status
              shows: drafts that differ from what was sent, invoices without
              a KSeF number or a UPO, invoices issued late, EU buyers without
              a VAT number, files skipped, Syncthing conflict files, KSeF
              session keys left unencrypted.
              With ksef-cli installed it ends with ksef selfcheck.
              Exits 1 when any of it is a warning or the selfcheck fails.
  rules       The figures a year's contributions are computed from, with
              their source and whether they are official, a forecast or not
              published yet, and the monthly health and social contributions
              that follow from them. YEAR defaults to this year.
  version     Print the version (also -v, --version).
  help        Show this help, or the help of CMD (the same as CMD -h).

Config: -c FILE, else $RYCZALT_CONFIG, else $XDG_CONFIG_HOME/ryczalt.conf
        (default ~/.config/ryczalt.conf)
Exit codes: 0 done, 1 an error or something to fix, 2 wrong use or config,
            3 a setup ryczalt does not handle
Docs: https://ryczalt.piotrkrzysztof.dev/en/commands/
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
func cmdVersion(args []string) error {
	flags := flag.NewFlagSet("version", flag.ContinueOnError)
	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}

	if flags.NArg() > 0 {
		return usageErr("version", "version takes no arguments, got %q", flags.Args())
	}

	fmt.Println(version)

	return nil
}

// cmdHelp prints the global help, or the help of the command it is given, as that
// command's -h prints it.
func cmdHelp(args []string) error {
	flags := flag.NewFlagSet("help", flag.ContinueOnError)
	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}

	switch {
	case flags.NArg() == 0:
		printUsage(os.Stdout, usage)

		return nil
	case flags.NArg() > 1:
		return usageErr("help", "help takes at most one command, got %q", flags.Args())
	case flags.Arg(0) == "help":
		printUsage(os.Stdout, helpText("help", nil))

		return nil
	}

	i := slices.IndexFunc(commands, func(c command) bool { return c.name == flags.Arg(0) })
	if i < 0 {
		return unknownCommand(flags.Arg(0))
	}

	if err := commands[i].run([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		return err
	}

	return nil
}

// unknownCommand is the usage error for a subcommand that does not exist.
func unknownCommand(name string) error {
	return usagef("unknown subcommand %q - run ryczalt -h for the list", name)
}

func main() { os.Exit(execute(os.Args[1:])) }

// execute runs the command args name and returns the exit code. Explicit help goes to
// stdout with code 0; a command line that asks for nothing gets the help on stderr
// with code 2.
func execute(args []string) int {
	// ryczalt alone is ryczalt -h, as the docs say
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printUsage(os.Stdout, usage)

		return 0
	}

	cmd := args[0]
	if cmd == "--version" || cmd == "-v" {
		cmd = "version"
	}

	run := cmdHelp
	if cmd != "help" {
		i := slices.IndexFunc(commands, func(c command) bool { return c.name == cmd })
		if i < 0 {
			return fail(unknownCommand(cmd))
		}

		run = commands[i].run
	}

	return fail(run(args[1:]))
}

// fail prints err on stderr unless it is nothing to report, and gives the exit code for it.
func fail(err error) int {
	var exit exitError

	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errFailed):
		return 1
	case errors.As(err, &exit):
		fmt.Fprintln(os.Stderr, paint(os.Stderr, red, "Error:"), err)

		return exit.code
	default:
		fmt.Fprintln(os.Stderr, paint(os.Stderr, red, "Error:"), err)

		return 1
	}
}

// errFailed makes main exit 1 without printing anything more: the report
// already says what failed.
var errFailed = errors.New("something needs attention")
