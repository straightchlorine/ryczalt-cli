package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// periodArg is how the PERIOD argument of paid is written: a month, or a range
// of two.
var periodArg = regexp.MustCompile(`^(\d{4}-\d{2})(?:\.\.(\d{4}-\d{2}))?$`)

const paidUsage = `usage: ryczalt paid [-c CONFIG] [--on DATE | --on-due] PERIOD [KIND [AMOUNT]]
       ryczalt paid [-c CONFIG] --list [YEAR]
PERIOD is a month (2026-10) or a range (2026-01..2026-10). KIND is zus
(social, health and FP/FS at the amounts due), social, health, fpfs or
ryczalt; none means zus and ryczalt. AMOUNT overrides the amount due`

// parsePaidArgs reads PERIOD [KIND [AMOUNT]] and the --on and --on-due
// values. Day-by-day choices are made later, by PlanPaid.
func parsePaidArgs(a []string, on string, onDue bool, today time.Time) (tax.PaidRequest, error) {
	if len(a) == 0 || len(a) > 3 || (on != "" && onDue) {
		return tax.PaidRequest{}, usagef("%s", paidUsage)
	}

	m := periodArg.FindStringSubmatch(a[0])
	if m == nil {
		return tax.PaidRequest{}, usagef("period %q is not a month like 2026-10 or a range like 2026-01..2026-10", a[0])
	}

	req := tax.PaidRequest{Override: -1, OnDue: onDue}
	var err error
	if req.First, err = time.Parse("2006-01", m[1]); err != nil {
		return tax.PaidRequest{}, usagef("month %q is not like 2026-11", m[1])
	}

	req.Last = req.First
	if m[2] != "" {
		if req.Last, err = time.Parse("2006-01", m[2]); err != nil {
			return tax.PaidRequest{}, usagef("month %q is not like 2026-11", m[2])
		}
	}

	if req.Last.Before(req.First) || req.First.Year() != req.Last.Year() {
		return tax.PaidRequest{}, usagef("a range must run forward within one year")
	}

	if len(a) > 1 {
		req.Kind = a[1]
		if err := payments.CheckKind(req.Kind, "zus"); err != nil {
			return tax.PaidRequest{}, usagef("%w", err)
		}
	}

	if len(a) == 3 {
		if req.Kind == "zus" || req.Kind == "" || req.First != req.Last {
			return tax.PaidRequest{}, usagef("an AMOUNT needs one month and one kind other than zus " +
				"(record social and health separately)")
		}

		var ok bool
		if req.Override, ok = money.Parse(a[2]); !ok || req.Override == 0 {
			return tax.PaidRequest{}, usagef("amount %q is not like 1758 or 830.58", a[2])
		}
	}

	req.PaidOn = today
	if on != "" {
		if req.PaidOn, err = time.Parse(time.DateOnly, on); err != nil {
			return tax.PaidRequest{}, usagef("--on wants a date like 2026-11-20, got %q", on)
		}
		if req.PaidOn.After(today) {
			return tax.PaidRequest{}, usagef("--on %s is in the future", on)
		}
	}

	return req, nil
}

// giveIDs gives each row an id of its day.
func giveIDs(rows []payments.Payment) {
	for i := range rows {
		rows[i].ID = payments.NewID(rows[i].PaidOn)
	}
}

// cmdPaid records payments for a month or a range, or lists a year's payments with --list.
func cmdPaid(args []string) error {
	flags, cfgFlag := commandFlags("paid")
	onFlag := flags.String("on", "", "date paid (default today)")
	onDue := flags.Bool("on-due", false, "record each month as paid on its deadline")
	list := flags.Bool("list", false, "list the payments of a year")
	flags.Usage = func() { fmt.Fprintln(os.Stderr, paidUsage) }

	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}
	if *list && (flagSet(flags, "on") || *onDue) {
		return usagef("--list shows payments and records none, so it takes neither --on nor --on-due")
	}

	today := todayWarsaw()
	if *list {
		_, l, err := openLedger(*cfgFlag, "")
		if err != nil {
			return err
		}

		printLedgerWarnings(l)

		return listPayments(l.Payments, l.LeftOut, flags.Args(), today)
	}

	req, err := parsePaidArgs(flags.Args(), *onFlag, *onDue, today)
	if err != nil {
		return err
	}

	c, l, err := openLedger(*cfgFlag, "fix it before recording a payment, or it may repeat one in it")
	printLedgerWarnings(l)
	if err != nil {
		return err
	}

	plan, err := planFromArchive(c, l.Payments, req, today)
	if err != nil {
		return err
	}

	if len(plan.Already) > 0 {
		fmt.Printf("%s already recorded, left as is: %s\n", tag(os.Stdout, cyan, "INFO"), strings.Join(plan.Already, ", "))
	}

	if err := plan.NothingToRecord(); err != nil {
		return err
	}

	files, err := recordRows(c, plan.Rows)
	if err != nil {
		return err
	}

	printPaid(c.Archive, plan.Rows, files)

	return nil
}

// openLedger loads the config and the payments ledger of its archive. With a
// refuse text, it also refuses while a payments file cannot be read: that file
// may hold the row the caller is about to write or to find, and refuse says
// why it matters. The ledger comes back with the refusal, so the caller can
// still show its warnings.
func openLedger(cfgFlag, refuse string) (config.Config, payments.Ledger, error) {
	c, err := loadConfig(cfgFlag)
	if err != nil {
		return config.Config{}, payments.Ledger{}, err
	}

	l, err := payments.Load(c.Archive)
	if err != nil {
		return config.Config{}, payments.Ledger{}, err
	}

	if refuse != "" && len(l.Unreadable) > 0 {
		return c, l, fmt.Errorf("%s cannot be read; %s", strings.Join(l.Unreadable, ", "), refuse)
	}

	return c, l, nil
}

// printLedgerWarnings prints what loading the ledger warned about.
func printLedgerWarnings(l payments.Ledger) {
	for _, s := range l.Warnings {
		fmt.Println(tag(os.Stdout, yellow, "WARN"), s)
	}
}

// recordRows gives each row an id and appends them to the ledger of c's
// archive. It returns the files written, relative to the archive.
func recordRows(c config.Config, rows []payments.Payment) ([]string, error) {
	giveIDs(rows)

	return payments.Record(c.Archive, rows)
}

// planFromArchive reads the invoices, builds the months of the request's year
// and plans the rows to record, given the payments ps already in the ledger.
// Invoices whose NBP rate could not be had are printed as warnings. A payment
// date that PlanPaid rejects is a usage error.
func planFromArchive(c config.Config, ps []payments.Payment, req tax.PaidRequest, today time.Time) (tax.PaidPlan, error) {
	b := newBooks(c)
	b.pays = ps

	if err := b.readInvoices(); err != nil {
		return tax.PaidPlan{}, err
	}

	b.found = nil // what reading the archive found is for check and status, not for paid

	months := b.year(req.First.Year(), today)
	for _, f := range b.found {
		fmt.Println(tag(os.Stdout, yellow, "WARN"), f.Text)
	}

	plan, err := tax.PlanPaid(req, months, b.pays, today)
	var badDate tax.DateError
	if errors.As(err, &badDate) {
		return tax.PaidPlan{}, usagef("%s", badDate.Text)
	}

	return plan, err
}

// printPaid says what a paid run recorded, and where.
func printPaid(archive string, rows []payments.Payment, files []string) {
	for _, r := range rows {
		fmt.Printf("%s %s  %s %-7s %10s PLN  paid %s\n", tag(os.Stdout, green, "OK"), r.ID,
			r.Period.Format("2006-01"), r.Kind, money.Text(money.Amount{Grosze: r.Grosze, Status: money.Official}), r.PaidOn.Format(time.DateOnly))
	}

	for _, f := range files {
		fmt.Printf("%s recorded in %s\n", tag(os.Stdout, cyan, "INFO"), filepath.Join(archive, f))
	}
}

// listPayments shows the payments of a year; a row left out as the second
// record of one transfer is shown too, marked, so its id can be voided.
func listPayments(ps, leftOut []payments.Payment, args []string, today time.Time) error {
	year := today.Year()
	if y, ok := parseYear(args); ok {
		year = y
	} else if len(args) > 0 {
		return usagef("%s", paidUsage)
	}

	rows := paymentTable(ps, leftOut, year)
	if len(rows) == 1 {
		fmt.Printf("No payments recorded for %d.\n", year)
		return nil
	}

	w := newReport(os.Stdout)
	printTable(w, rows, []bool{false, false, false, false, true}, func(r, col int) string {
		if r == 0 {
			return bold
		}
		if col == 0 {
			return dim
		}

		return ""
	})

	return w.flush()
}

// paymentTable is the header and the rows of the payments made in year or for
// a month of it, sorted by the day paid.
func paymentTable(ps, leftOut []payments.Payment, year int) [][]string {
	all := slices.Concat(ps, leftOut)
	slices.SortStableFunc(all, func(a, b payments.Payment) int { return a.PaidOn.Compare(b.PaidOn) })

	rows := [][]string{{"Id", "Paid on", "For", "Kind", "PLN"}}
	for _, p := range all {
		if p.PaidOn.Year() == year || p.Period.Year() == year {
			kind := p.Kind
			if slices.ContainsFunc(leftOut, func(l payments.Payment) bool { return l.ID == p.ID }) {
				kind += " (not counted)"
			}

			rows = append(rows, []string{
				p.ID, p.PaidOn.Format(time.DateOnly), p.Period.Format("2006-01"),
				kind, money.Text(money.Amount{Grosze: p.Grosze, Status: money.Official}),
			})
		}
	}

	return rows
}

// cmdVoid appends a void row for each given payment id.
func cmdVoid(args []string) error {
	flags, cfgFlag := commandFlags("void")
	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}
	if flags.NArg() == 0 {
		return usagef("usage: ryczalt void [-c CONFIG] ID...  (ids from ryczalt paid --list)")
	}

	c, l, err := openLedger(*cfgFlag, "fix it before voiding a payment, or the id may be in it")
	if err != nil {
		return err
	}

	rows, err := payments.VoidRows(slices.Concat(l.Payments, l.LeftOut), flags.Args(), todayWarsaw())
	if err != nil {
		return err
	}

	files, err := recordRows(c, rows)
	if err != nil {
		return err
	}

	for _, r := range rows {
		fmt.Printf("%s voided %s (%s)\n", tag(os.Stdout, green, "OK"), r.Voids, filepath.Join(c.Archive, files[0]))
	}

	return nil
}
