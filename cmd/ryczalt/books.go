package main

import (
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// nbpURL is where the commands look rates up; tests point it at a fake server.
var nbpURL = nbp.DefaultURL

// newNBPClient is the client the commands use: NBP, the cache directory, the
// program's clock.
func newNBPClient() nbp.Client {
	return nbp.Client{BaseURL: nbpURL, Dir: cacheDir(), UserAgent: "ryczalt/" + version, Now: clock}
}

// plnLookup is how the commands convert an invoice to PLN under c's revenue
// basis, at NBP's rates. Only an invoice in a foreign currency needs the rate
// cache, so a missing cache directory is an error of that lookup alone.
func plnLookup(c config.Config) tax.PLNFunc {
	client := newNBPClient()

	rate := func(currency string, revenue time.Time) (nbp.Rate, error) {
		if client.Dir == "" {
			return nbp.Rate{}, usagef("no place for the NBP rate cache: the home directory is unknown; " +
				"set XDG_CACHE_HOME")
		}

		return client.Rate(currency, revenue)
	}

	return func(inv archive.Invoice) (int64, nbp.Rate, error) {
		return tax.RevenuePLN(inv, c.RevenueBasis, rate)
	}
}

// books is what a command reads before it computes: the config, and the invoices and
// payments of its archive. found collects the findings of reading and computing, in order.
type books struct {
	c     config.Config
	invs  []archive.Invoice
	pays  []payments.Payment
	found []finding.Finding
	pln   tax.PLNFunc
}

// newBooks returns books for c with nothing read yet.
func newBooks(c config.Config) *books {
	return &books{c: c, pln: plnLookup(c)}
}

// openBooks loads the config that the -c flag, the environment or the
// default names.
func openBooks(cfgFlag string) (*books, error) {
	c, err := loadConfig(cfgFlag)
	if err != nil {
		return nil, err
	}

	return newBooks(c), nil
}

// readInvoices reads the archive; what it found out about the files goes to found.
func (b *books) readInvoices() error {
	invs, found, err := archive.Read(b.c.Archive, b.c.NIP)
	if err != nil {
		return err
	}

	b.invs = invs
	b.found = append(b.found, found...)

	return nil
}

// readPayments reads the payments ledger; its warnings go to found.
func (b *books) readPayments() error {
	l, err := payments.Load(b.c.Archive)
	if err != nil {
		return err
	}

	b.pays = l.Payments
	b.found = append(b.found, finding.AsWarnings("payments", l.Warnings)...)

	return nil
}

// readAll reads the invoices, then the payments.
func (b *books) readAll() error {
	if err := b.readInvoices(); err != nil {
		return err
	}

	return b.readPayments()
}

// year builds the months of year, up to the month of today. The notes from building
// them go to found as warnings of the group rates.
func (b *books) year(year int, today time.Time) []tax.Month {
	months, notes := tax.BuildYear(b.c, b.invs, b.pays, year, today, b.pln)
	b.found = append(b.found, finding.AsWarnings("rates", notes)...)

	return months
}

// carried returns last year's months that still have something open, while the window
// for them lasts. The notes from building them go to found.
func (b *books) carried(year int, today time.Time) []tax.Month {
	open, notes := tax.CarriedOver(b.c, b.invs, b.pays, year, today, b.pln)
	b.found = append(b.found, finding.AsWarnings("rates", notes)...)

	return open
}

// status builds what ryczalt status shows for year: this year's months with last year's
// open ones in front, and the findings of reading and computing them.
func (b *books) status(year int, today time.Time) (tax.StatusView, []finding.Finding) {
	months := b.year(year, today)
	carried := b.carried(year, today)

	b.found = append(b.found, archive.CheckInvoices(b.invs)...)
	if f, ok := tax.HealthCliff(b.c, months, b.pays, year, today); ok {
		b.found = append(b.found, f)
	}

	return tax.StatusOf(b.c, year, today, append(carried, months...)), b.found
}

// yearCommand is the start of the commands that take a year: it reads the flags, the
// day and the year (the last settled one unless given), then the books, and builds the
// months of the year.
func yearCommand(name string, args []string) (b *books, year int, today time.Time, months []tax.Month, err error) {
	flags, cfgFlag := commandFlags(name)
	todayOf := todayFlag(flags, "pretend today is `DATE`", "2027-03-01")
	if err := parseFlags(flags, args); err != nil {
		return nil, 0, time.Time{}, nil, usagef("%w", err)
	}

	today, err = todayOf()
	if err != nil {
		return nil, 0, time.Time{}, nil, err
	}

	year = tax.SettledYear(today)
	switch y, ok := parseYear(flags.Args()); {
	case ok:
		year = y
	case flags.NArg() > 1:
		return nil, 0, time.Time{}, nil, usageErr(name, "%s takes at most one YEAR, like 2026, got %q", name, flags.Args())
	case flags.NArg() == 1:
		return nil, 0, time.Time{}, nil, usageErr(name, "%s takes a YEAR like 2026, got %q", name, flags.Arg(0))
	}

	b, err = openBooks(*cfgFlag)
	if err != nil {
		return nil, 0, time.Time{}, nil, err
	}

	if err := b.readAll(); err != nil {
		return nil, 0, time.Time{}, nil, err
	}

	return b, year, today, b.year(year, today), nil
}
