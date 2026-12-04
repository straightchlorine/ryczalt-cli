package register

import (
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

func dayOf(t *testing.T, s string) time.Time {
	t.Helper()

	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

// plnOf converts an invoice in PLN: its total in grosze.
func plnOf(inv archive.Invoice) (int64, nbp.Rate, error) {
	return money.RoundGrosze(inv.Total), nbp.Rate{}, nil
}

// plnInvoice is an invoice in PLN with the revenue on end, issued on issued.
func plnInvoice(t *testing.T, number, issued, end string, total *big.Rat) archive.Invoice {
	t.Helper()

	return archive.Invoice{
		Number: number, Issued: dayOf(t, issued), ServiceEnd: dayOf(t, end),
		Currency: "PLN", Total: total,
	}
}

// Rows are ordered by revenue date, then by document number. The entry date is
// the issue date, or the revenue date when that is later.
func TestRowsOrderAndEntryDate(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: dayOf(t, "2026-01-01")}
	invs := []archive.Invoice{
		plnInvoice(t, "Z", "2026-03-02", "2026-02-28", big.NewRat(300, 1)),
		plnInvoice(t, "C", "2026-01-05", "2026-01-31", big.NewRat(100, 1)), // issued before the revenue date
		plnInvoice(t, "A", "2026-03-02", "2026-02-28", big.NewRat(200, 1)),
		plnInvoice(t, "OLD", "2025-12-05", "2025-12-31", big.NewRat(900, 1)), // another year
	}

	rows, notes, unrated := Rows(c, invs, 2026, plnOf)
	if len(notes) != 0 || len(unrated) != 0 || len(rows) != 3 {
		t.Fatalf("%d rows, notes %v, unrated %v", len(rows), notes, unrated)
	}

	want := []struct {
		doc, revenue, entered string
		lp                    int
		grosze                int64
	}{
		{"C", "2026-01-31", "2026-01-31", 1, 10000},
		{"A", "2026-02-28", "2026-03-02", 2, 20000},
		{"Z", "2026-02-28", "2026-03-02", 3, 30000},
	}

	for i, w := range want {
		r := rows[i]
		if r.Doc != w.doc || r.Lp != w.lp || r.Grosze != w.grosze ||
			r.Revenue.Format(time.DateOnly) != w.revenue || r.Entered.Format(time.DateOnly) != w.entered {
			t.Errorf("row %d: %+v, want %+v", i+1, r, w)
		}
	}
}

// An entry is late when it is made after the 20th of the month after the
// revenue, or after the next working day when the 20th is a day off.
func TestRowLate(t *testing.T) {
	cases := []struct {
		revenue, entered string
		want             bool
		why              string
	}{
		{"2026-10-31", "2026-11-20", false, "the 20th itself, a Friday"},
		{"2026-10-31", "2026-11-21", true, "the day after"},
		{"2026-11-05", "2026-12-21", false, "20 December 2026 is a Sunday: Monday the 21st is in time"},
		{"2026-11-05", "2026-12-22", true, "a day past the Monday"},
		{"2026-05-31", "2026-06-22", false, "20 June 2026 is a Saturday: Monday the 22nd is in time"},
		{"2026-05-31", "2026-06-23", true, "a day past the Monday"},
		{"2026-12-31", "2027-01-20", false, "December into January, a Wednesday"},
		{"2026-12-31", "2027-01-21", true, "the day after"},
		{"2026-03-31", "2026-04-21", true, "issued on the 21st for a revenue of 31 March: 20 April 2026 is a Monday"},
	}

	for _, c := range cases {
		r := Row{Revenue: dayOf(t, c.revenue), Entered: dayOf(t, c.entered)}
		if got := r.Late(); got != c.want {
			t.Errorf("revenue %s, entered %s: late %v, want %v (%s)", c.revenue, c.entered, got, c.want, c.why)
		}
	}
}

// In an ordinary year the register total equals the year's revenue, to the
// grosze.
func TestRowsTotalIsTheYearsRevenue(t *testing.T) {
	c := config.Config{
		Rate: "12", RevenueBasis: "period_end", BusinessStart: dayOf(t, "2026-01-01"),
		PreferentialUntil: dayOf(t, "2027-12-01"),
	}
	invs := []archive.Invoice{
		plnInvoice(t, "INV-01", "2026-02-02", "2026-01-31", big.NewRat(100440, 100)),
		plnInvoice(t, "INV-03", "2026-04-02", "2026-03-31", big.NewRat(250033, 100)),
		plnInvoice(t, "INV-12", "2027-01-04", "2026-12-31", big.NewRat(1, 100)),
	}
	today := dayOf(t, "2027-03-01")

	rows, notes, _ := Rows(c, invs, 2026, plnOf)
	months, found := tax.BuildYear(c, invs, nil, 2026, today, plnOf)
	if len(notes) != 0 || len(found) != 0 {
		t.Fatalf("register notes %v, year notes %v", notes, found)
	}

	var total int64
	for _, r := range rows {
		total += r.Grosze
	}

	// 1 004.40 + 2 500.33 + 0.01
	if s := tax.SettleYear(c, months, nil, 2026, today); total != 350474 || s.Revenue.Grosze != 350474 {
		t.Errorf("register %d, year %d, want 350474", total, s.Revenue.Grosze)
	}
}

// An invoice dated before the business started is in the register and not in
// the year's figures. The register's note uses the wording of the year's own note.
func TestRowsNoteAnInvoiceBeforeTheBusinessStarted(t *testing.T) {
	c := config.Config{
		Rate: "12", RevenueBasis: "period_end", BusinessStart: dayOf(t, "2026-03-01"),
		PreferentialUntil: dayOf(t, "2027-12-01"),
	}
	invs := []archive.Invoice{
		plnInvoice(t, "INV-02", "2026-03-02", "2026-02-28", big.NewRat(1000, 1)),
		plnInvoice(t, "INV-03", "2026-04-02", "2026-03-31", big.NewRat(2000, 1)),
	}
	today := dayOf(t, "2027-03-01")

	rows, notes, _ := Rows(c, invs, 2026, plnOf)
	_, yearNotes := tax.BuildYear(c, invs, nil, 2026, today, plnOf)

	want := "INV-02: revenue on 2026-02-28, before tax.business_start; not counted"
	if len(rows) != 2 || len(notes) != 1 || notes[0] != want {
		t.Errorf("%d rows, notes %q, want 2 rows and %q", len(rows), notes, want)
	}

	if len(yearNotes) != 1 || yearNotes[0] != want {
		t.Errorf("the year sheet says %q, want %q", yearNotes, want)
	}
}

// The deadline is the 20th of the month after the revenue, or the next working day when that is a day off.
func TestEntryDeadline(t *testing.T) {
	cases := []struct {
		revenue   time.Time
		want, why string
	}{
		{time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC), "2026-06-22", "20 June 2026 is a Saturday"},
		{time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "2027-01-20", "December into January, Wednesday"},
		{time.Date(2019, 5, 31, 0, 0, 0, 0, time.UTC), "2019-06-21", "20 June 2019 is Boze Cialo, a Thursday"},
	}

	for _, c := range cases {
		if got := entryDeadline(c.revenue).Format(time.DateOnly); got != c.want {
			t.Errorf("entryDeadline(%s) = %s, want %s (%s)", c.revenue.Format(time.DateOnly), got, c.want, c.why)
		}
	}
}

// An invoice whose NBP rate cannot be fetched is left out, named in unrated
// and noted; the others stay.
func TestRowsUnrated(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: dayOf(t, "2026-01-01")}
	invs := []archive.Invoice{
		plnInvoice(t, "INV-01", "2026-02-02", "2026-01-31", big.NewRat(1000, 1)),
		{Number: "INV-02", Issued: dayOf(t, "2026-03-02"), ServiceEnd: dayOf(t, "2026-02-28"), Currency: "EUR", Total: big.NewRat(500, 1)},
	}

	pln := func(inv archive.Invoice) (int64, nbp.Rate, error) {
		if inv.Currency != "PLN" {
			return 0, nbp.Rate{}, errors.New("no NBP rate yet")
		}

		return plnOf(inv)
	}

	rows, notes, unrated := Rows(c, invs, 2026, pln)
	if len(rows) != 1 || rows[0].Doc != "INV-01" || !slices.Equal(unrated, []string{"INV-02"}) ||
		len(notes) != 1 || notes[0] != "INV-02: no NBP rate yet; left out" {
		t.Errorf("rows %+v, notes %q, unrated %q", rows, notes, unrated)
	}
}
