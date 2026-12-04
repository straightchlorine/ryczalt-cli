package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// newDates are the days a new invoice is for: the month of work, as its first
// and its last day, and the day of issue.
type newDates struct {
	service, serviceTo, issued time.Time
}

// workDates works out the dates of a new invoice. The month of work is month
// when one is named, else the month before today; it is issued on the first of
// the next month, or today if later, or on date when one is given.
func workDates(today time.Time, month string, named bool, date string) (newDates, error) {
	service := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	if named {
		t, err := time.Parse("2006-01", month)
		if err != nil {
			return newDates{}, usagef("month %q is not like 2026-11", month)
		}
		service = t
	}

	d := newDates{service: service, serviceTo: service.AddDate(0, 1, -1), issued: service.AddDate(0, 1, 0)}
	if today.After(d.issued) {
		d.issued = today
	}

	if date != "" {
		t, err := time.Parse(time.DateOnly, date)
		if err != nil {
			return newDates{}, usagef("--date wants a date like 2026-12-01, got %q", date)
		}
		d.issued = t
	}

	if d.issued.Before(d.serviceTo) {
		return newDates{}, fmt.Errorf("issue date %s is before the work ends on %s",
			d.issued.Format(time.DateOnly), d.serviceTo.Format(time.DateOnly))
	}

	return d, nil
}

// newDraft is a new invoice as it is to be written, with what the command
// reports about it.
type newDraft struct {
	number   string
	inv      archive.Invoice // currency and total, as the report shows them
	dates    newDates
	due      time.Time
	rate     nbp.Rate
	revenue  int64
	file     []byte // the invoice.json to write
	notes    []string
	tmplPath string // where the draft was copied from, for messages
}

// newTemplate is the invoice a new one is copied from: the newest readable
// draft in a folder before the month of issue.
type newTemplate struct {
	path string
	text []byte
	prev archive.Invoice // what the draft says about itself
}

// loadTemplate reads the draft that a new invoice for folder is copied from.
func loadTemplate(root, folder string) (newTemplate, error) {
	path, err := archive.LatestDraft(root, folder)
	if err != nil {
		return newTemplate{}, err
	}

	text, err := os.ReadFile(path)
	if err != nil {
		return newTemplate{}, err
	}

	prev, _, _ := archive.ReadDraft(text)

	return newTemplate{path: path, text: text, prev: prev}, nil
}

// draftNew builds the invoice.json for number from the template, after
// refusing a number that invs holds. It also refuses a draft that every other
// command would count as work for another month. It does not write the draft.
func draftNew(c config.Config, invs []archive.Invoice, pln tax.PLNFunc, tmpl newTemplate, number string, d newDates) (newDraft, error) {
	if i := slices.IndexFunc(invs, func(v archive.Invoice) bool { return v.Number == number }); i >= 0 {
		return newDraft{}, fmt.Errorf("invoice %s already exists (%s); give another --number", number, invs[i].Source)
	}

	due := calendar.ShiftDeadline(c.ClientCalendar, d.issued.AddDate(0, 0, c.PaymentDays))

	inv := archive.Invoice{Number: number, Issued: d.issued, ServiceEnd: d.serviceTo, Currency: tmpl.prev.Currency, Total: tmpl.prev.Total}
	if inv.Currency == "PLN" {
		return newDraft{}, errors.New("new handles foreign-currency invoices only so far")
	}

	revenue, rate, err := pln(inv)
	if err != nil {
		return newDraft{}, err
	}

	fields := archive.DraftFields{
		Issued:      d.issued,
		Due:         due,
		ServiceFrom: d.service,
		ServiceTo:   d.serviceTo,
		RateDate:    rate.Date,
		PLN:         revenue,
	}

	out, notes, err := archive.NextDraft(tmpl.text, number, fields)
	if err != nil {
		return newDraft{}, fmt.Errorf("%s: %w", tmpl.path, err)
	}

	// the month of work is read from the period sentence, but only within
	// archive.MaxLateMonths of the issue month; otherwise from the issue date alone
	if read, _, err := archive.ReadDraft(out); err != nil {
		return newDraft{}, fmt.Errorf("%s: %w", tmpl.path, err)
	} else if read.ServiceEnd.Format("2006-01") != d.service.Format("2006-01") {
		return newDraft{}, fmt.Errorf("a draft issued on %s would count as work for %s, not %s: "+
			"the work is read from the period sentence in the payment terms, and only when the invoice is issued "+
			"within %d months of the work; issue it within %d months of the work, "+
			"and keep the sentence \"from DD Month YYYY to DD Month YYYY\" in the template's payment terms",
			d.issued.Format(time.DateOnly), read.ServiceEnd.Format("2006-01"), d.service.Format("2006-01"),
			archive.MaxLateMonths, archive.MaxLateMonths)
	}

	return newDraft{
		number: number, inv: inv, dates: d, due: due, rate: rate, revenue: revenue,
		file: out, notes: notes, tmplPath: tmpl.path,
	}, nil
}

// writeNewFile creates path with data, never over a file that is there.
func writeNewFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	return createNew(path, 0o644, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

// createNew creates path with mode perm and lets fill write it, never over a
// file that is there. The data is on disk before it returns. A file that could
// not be written whole is removed: a partial archive file is worse than none.
func createNew(path string, perm os.FileMode, fill func(f *os.File) error) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists, leaving it alone", path)
	}
	if err != nil {
		return err
	}

	err = fill(f)
	if err == nil {
		err = f.Sync() // so that a crash leaves no empty file the caller counts as written
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err != nil {
		_ = os.Remove(path) // the write error is the one to report
		return fmt.Errorf("%s: %w", path, err)
	}

	return nil
}

// monthAfterNew is the month of work computed with the new invoice in the
// archive, to show what the month costs. It is false when the month cannot be computed.
func monthAfterNew(c config.Config, service, today time.Time) (tax.Month, bool) {
	after := newBooks(c)
	if err := after.readInvoices(); err != nil {
		return tax.Month{}, false
	}

	_ = after.readPayments() // without them the month shows what is due, not what is paid
	months := after.year(service.Year(), today)
	i := slices.IndexFunc(months, func(m tax.Month) bool { return m.Start.Equal(service) })
	if i < 0 {
		return tax.Month{}, false
	}

	return months[i], true
}

// printNew says where a new invoice was written and what its month costs.
func printNew(path string, d newDraft, cost tax.Month, haveCost bool) error {
	w := newReport(os.Stdout)
	label := func(s string) string { return paint(w, dim, fmt.Sprintf("         %-9s", s)) }

	w.printf("%s wrote %s\n", tag(w, green, "OK"), path)
	w.printf("%s %s, issued %s, due %s\n", label("invoice"), paint(w, bold, d.number), shortDay(d.dates.issued), shortDay(d.due))
	w.printf("%s %s to %s\n", label("work"), d.dates.service.Format(time.DateOnly), d.dates.serviceTo.Format(time.DateOnly))
	w.printf("%s %s PLN per %s, NBP table %s of %s\n", label("rate"), d.rate.Mid, d.inv.Currency, d.rate.Table, d.rate.Date)
	w.printf("%s %s %s = %s PLN\n", label("revenue"), d.inv.Total.FloatString(2), d.inv.Currency,
		paint(w, bold, money.Text(money.Amount{Grosze: d.revenue, Status: money.Official})))

	if haveCost {
		zus := cost.ZUSDue()
		total := zus.Plus(cost.Ryczalt)
		w.printf("%s by %s: ryczalt %s*, zus %s, total %s PLN\n", label("to pay"), shortDay(cost.Due),
			money.ShortText(cost.Ryczalt), money.Text(zus), paint(w, bold, money.Text(total)))
	}

	w.printf("%s copied from %s; review the notes in Invoify before exporting\n",
		tag(w, cyan, "INFO"), filepath.Join(filepath.Base(filepath.Dir(d.tmplPath)), archive.DraftName))
	for _, n := range d.notes {
		w.println(tag(w, yellow, "WARN"), n)
	}

	return w.flush()
}

// cmdNew writes the next invoice.json into the issue month's folder, never over an existing one.
func cmdNew(args []string) error {
	flags, cfgFlag := commandFlags("new")
	dateFlag := flags.String("date", "", "issue `DATE` (default the 1st of the next month, or today if later)")
	numberFlag := flags.String("number", "", "invoice `NUMBER` (default the previous one, renumbered)")

	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: ryczalt new [-c CONFIG] [--date DATE] [--number NUMBER] [MONTH]\n"+
			"MONTH is the month of work (default last month); the invoice goes to the folder of the issue month.")
	}

	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return usagef("too many arguments")
	}

	today := todayWarsaw()
	dates, err := workDates(today, flags.Arg(0), flags.NArg() == 1, *dateFlag)
	if err != nil {
		return err
	}

	folder := dates.issued.Format("2006-01")

	b, err := openBooks(*cfgFlag)
	if err != nil {
		return err
	}

	c := b.c

	tmpl, err := loadTemplate(c.Archive, folder)
	if err != nil {
		return err
	}

	number, err := archive.NextNumber(tmpl.prev, *numberFlag, folder)
	if err != nil {
		return err
	}

	if err := b.readInvoices(); err != nil {
		return err
	}

	draft, err := draftNew(c, b.invs, b.pln, tmpl, number, dates)
	if err != nil {
		return err
	}

	path := filepath.Join(c.Archive, folder, archive.DraftName)
	if err := writeNewFile(path, draft.file); err != nil {
		return err
	}

	cost, haveCost := monthAfterNew(c, dates.service, today)

	return printNew(path, draft, cost, haveCost)
}
