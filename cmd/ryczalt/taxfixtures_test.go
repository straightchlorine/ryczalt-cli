package main

import (
	"slices"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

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

// unratedArchive is an archive of January to March 2026, March's NBP rate
// unavailable, and the config for it; today is 1 March 2027.
func unratedArchive(t *testing.T) string {
	t.Helper()
	fakeNBPDownFor(t, "2026-03-30")
	oldClock := clock
	clock = func() time.Time { return time.Date(2027, 3, 1, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{
		"2026-02/INV-01.xml": archivetest.FA("INV-01", "2026-02-01", "2026-01-31"),
		"2026-03/INV-02.xml": archivetest.FA("INV-02", "2026-03-01", "2026-02-28"),
		"2026-04/INV-03.xml": archivetest.FA("INV-03", "2026-04-01", "2026-03-31"),
	})

	return writeConfig(t, root, "business_start=2025-06", "business_start=2026-01", "ulga_until=2025-12", "ulga_until=",
		"[jpk]\nfirst_name=Jan\nsurname=Testowy\nbirth_date=1990-01-01\ntax_office=1471\n")
}

// gappedArchive is an archive of 2026 with every month invoiced up to October
// but June, and the config for it; today is 25 November 2026, so June's
// invoice deadline has passed and November's has not.
func gappedArchive(t *testing.T) string {
	t.Helper()
	fakeNBPFlat(t)
	oldClock := clock
	clock = func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	files := map[string]string{}
	for m := 1; m <= 10; m++ {
		if m == 6 {
			continue
		}

		start := time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		issued := start.AddDate(0, 1, 0)
		files[issued.Format("2006-01")+"/INV-"+start.Format("01")+".xml"] = archivetest.FA("INV-"+start.Format("01"),
			issued.Format(time.DateOnly), start.AddDate(0, 1, -1).Format(time.DateOnly))
	}

	root := archivetest.WriteTree(t, files)
	return writeConfig(t, root, "business_start=2025-06", "business_start=2026-01", "ulga_until=2025-12", "ulga_until=",
		"[jpk]\nfirst_name=Jan\nsurname=Testowy\nbirth_date=1990-01-01\ntax_office=1471\n")
}

// payInFull is a payment of each kind for every month, made on its due day and as large
// as the month owes. The months in skip get none, and neither does a kind that owes nothing.
func payInFull(months []tax.Month, skip ...time.Month) []payments.Payment {
	var pays []payments.Payment
	for _, m := range months {
		if slices.Contains(skip, m.Start.Month()) {
			continue
		}

		for kind, g := range map[string]int64{"social": m.Social.Grosze, "health": m.Health.Grosze, "ryczalt": m.Ryczalt.Grosze} {
			if g > 0 {
				pays = append(pays, payments.Payment{ID: m.Start.Format("2006-01") + kind, PaidOn: m.Due, Period: m.Start, Kind: kind, Grosze: g})
			}
		}
	}

	return pays
}
