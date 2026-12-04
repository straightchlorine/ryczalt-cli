package tax

import (
	"math/big"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
)

// day parses a YYYY-MM-DD date.
func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

// flatPLN converts every invoice at 4.0000 PLN per unit, from a table dated
// the day before the revenue date. Unlike testPLN in cmd/ryczalt/fakenbp_test.go
// it never refuses a table that is not out yet.
func flatPLN(c config.Config) PLNFunc {
	rate := func(_ string, revenue time.Time) (nbp.Rate, error) {
		return nbp.Rate{
			Mid:   "4.0000",
			Table: "001/A/NBP/2026",
			Date:  revenue.AddDate(0, 0, -1).Format(time.DateOnly),
		}, nil
	}

	return func(inv archive.Invoice) (int64, nbp.Rate, error) {
		return RevenuePLN(inv, c.RevenueBasis, rate)
	}
}

// eurInvoices is one 3333 EUR invoice for each month from..to of 2026.
func eurInvoices(from, to int) []archive.Invoice {
	var invs []archive.Invoice
	for m := from; m <= to; m++ {
		start := time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		invs = append(invs, archive.Invoice{Number: start.Format("INV-2006-01"), Issued: start.AddDate(0, 1, 0),
			ServiceEnd: start.AddDate(0, 1, -1), Currency: "EUR", Total: money.Rat(333300)})
	}

	return invs
}

// plnInvoices is one PLN invoice of total (zloty, exact) for each month
// from..to of 2026, issued on the 1st of the next month.
func plnInvoices(from, to int, total *big.Rat) []archive.Invoice {
	var invs []archive.Invoice
	for m := from; m <= to; m++ {
		start := time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		invs = append(invs, archive.Invoice{
			Number: start.Format("INV-2006-01"), Issued: start.AddDate(0, 1, 0),
			ServiceEnd: start.AddDate(0, 1, -1), Currency: "PLN", Total: total,
		})
	}

	return invs
}

// ryczaltConfig is a business that started on 1 January 2026, on the given
// ryczałt rate, with the preferential ZUS and chorobowa.
func ryczaltConfig(t *testing.T, rate string) config.Config {
	t.Helper()

	return config.Config{
		Rate: rate, RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true,
	}
}
