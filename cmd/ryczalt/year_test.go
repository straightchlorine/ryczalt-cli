package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// A whole 2026 at 13 332.00 PLN a month (3333 EUR at 4.0000), preferential
// ZUS with chorobowa, every month paid on its deadline. By hand:
//   - revenue 12 x 13 332.00 = 159 984.00
//   - social paid in 2026: January..November's, 11 x 456.18 = 5 017.98
//     (December's is paid in January 2027)
//   - health paid in 2026: 4 x 498.35 + 7 x 830.58 = 7 807.46, half 3 903.73
//   - base 159 984.00 - 8 921.71 = 151 062.29 -> 151 062; 12% = 18 127.44 -> 18 127
//   - advances: all twelve, 19 198 (12% of the whole year's revenue, month by month)
//   - refund 19 198 - 18 127 = 1 071
//   - health: 159 984.00 - 5 017.98 = 154 966.02, bracket 60k-300k:
//     9% of 12 x 9 228.64 = 9 966.93 against 8 638.04 billed month by month, top-up 1 328.89
func TestPrintYearOfCompleteYear(t *testing.T) {
	fakeNBPFlat(t)
	oldClock := clock
	clock = func() time.Time { return time.Date(2027, 3, 1, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })

	invs := eurInvoices(1, 12)

	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}
	today := day(t, "2027-03-01")

	months, notes := tax.BuildYear(c, invs, nil, 2026, today, testPLN(t, c))
	if len(notes) > 0 {
		t.Fatal(notes)
	}

	pays := payInFull(months)

	months, _ = tax.BuildYear(c, invs, pays, 2026, today, testPLN(t, c)) // built a second time, with the payments
	s := tax.SettleYear(c, months, pays, 2026, today)

	got := map[string]int64{"revenue": s.Revenue.Grosze, "social": s.SocialPaid, "health": s.HealthPaid,
		"base": s.Base, "tax": s.Tax, "advances": s.Advances, "result": s.Result,
		"year health": s.HealthYear.Grosze, "monthly health": s.HealthMonthly, "settle": s.HealthSettle}
	want := map[string]int64{"revenue": 15998400, "social": 501798, "health": 780746,
		"base": 15106200, "tax": 1812700, "advances": 1919800, "result": -107100,
		"year health": 996693, "monthly health": 863804, "settle": 132889}

	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %d, want %d", k, got[k], w)
		}
	}

	if !s.Complete || s.Months != 12 || s.Bracket != 1 {
		t.Errorf("complete=%v months=%d bracket=%d", s.Complete, s.Months, s.Bracket)
	}

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, s, months, pays, today))
	out := w.b.String()
	if strings.Contains(out, "~") || strings.Contains(out, "estimate") {
		t.Errorf("a complete year shows no estimate:\n%s", out)
	}

	lines := []string{
		"  invoiced                  Jan-Dec      12 of 12 months",
		"  ZUS paid                  Jan-Dec      12 of 12 months",
		"    - social ZUS paid           -5 017.98  for Jan-Nov, paid in 2026",
		"    - 50% of health ZUS paid    -3 903.73  half of 7 807.46: ryczalt deducts half",
		"    = refund                     1 071.00",
		"    - billed month by month     -8 638.04  Jan-Apr 498.35, May-Dec 830.58",
		"    = to pay by 20 May           1 328.89  Jan-Apr billed at 498.35 instead of 830.58",
		"PIT-28 for 2026  filed 2027-02-15 to 2027-04-30",
	}

	for _, want := range lines {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// invoicedYearArchive is an archive of 2026 with every month invoiced, and the
// config for it; the clock is 31 December 2026.
func invoicedYearArchive(t *testing.T) string {
	t.Helper()
	fakeNBPFlat(t)
	oldClock := clock
	clock = func() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	files := map[string]string{}
	for m := 1; m <= 12; m++ {
		start := time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		issued := start.AddDate(0, 1, 0)
		files[issued.Format("2006-01")+"/INV-"+start.Format("01")+".xml"] = archivetest.FA("INV-"+start.Format("01"),
			issued.Format(time.DateOnly), start.AddDate(0, 1, -1).Format(time.DateOnly))
	}

	return writeConfig(t, archivetest.WriteTree(t, files),
		"business_start=2025-06", "business_start=2026-01", "ulga_until=2025-12", "ulga_until=")
}

// rowOf is the line of out that starts with label once its indent is gone.
func rowOf(t *testing.T, out, label string) string {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), label) {
			return l
		}
	}

	t.Fatalf("no row %q in:\n%s", label, out)
	return ""
}

// March's NBP rate cannot be had: its revenue is unknown, so nothing that
// depends on the revenue may print a number, and no estimate is made from it.
func TestYearWithoutRateIsNA(t *testing.T) {
	fakeNBPDownFor(t, "2026-03-30") // March's revenue date is 31 March: the table of the 30th
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}

	cases := map[string]struct {
		invs  []archive.Invoice
		today string
	}{
		"complete year":  {eurInvoices(1, 12), "2027-03-01"},
		"year under way": {eurInvoices(1, 10), "2026-11-25"},
	}

	for name, c2 := range cases {
		today := day(t, c2.today)
		oldClock := clock
		clock = func() time.Time { return today.Add(12 * time.Hour) }
		t.Cleanup(func() { clock = oldClock })

		months, _ := tax.BuildYear(c, c2.invs, nil, 2026, today, testPLN(t, c))
		s := tax.SettleYear(c, months, nil, 2026, today)

		if s.Revenue.Status != money.Unknown || strings.Join(s.Unrated, ",") != "INV-2026-03" {
			t.Fatalf("%s: revenue %v, unrated %v", name, s.Revenue.Status, s.Unrated)
		}

		w := newReport(nil)
		printYear(w, tax.ViewYear(c, s, months, nil, today))
		out := w.b.String()

		labels := []string{"revenue", "= taxable base", "ryczalt 12%", "= to pay or refund",
			"= yearly base", "due for the year", "- billed month by month", "= difference"}

		for _, label := range labels {
			if row := rowOf(t, out, label); !strings.Contains(row, "n/a") {
				t.Errorf("%s: %q must be n/a: %q", name, label, row)
			}
		}

		if strings.Contains(out, "~") || strings.Contains(out, "year-end estimate  ") || strings.Contains(out, "Estimated") {
			t.Errorf("%s: no estimate from an unknown revenue:\n%s", name, out)
		}

		found := tax.SheetFindings(c, s, nil)
		if len(found) == 0 || found[0].Level != finding.Warn || !strings.Contains(found[0].Text, "INV-2026-03") {
			t.Errorf("%s: want a warning naming the invoice, got %v", name, found)
		}
	}
}

func TestUnratedInvoiceStopsTheYearEndCommands(t *testing.T) {
	cfg := unratedArchive(t)

	// forms: no firm figures, an error that names the invoice
	out, err := run(t, cmdForms, "-c", cfg, "--today", "2027-03-01", "2026")
	if err == nil || errors.Is(err, errFailed) || !strings.Contains(err.Error(), "INV-03") ||
		!strings.Contains(err.Error(), "leave their revenue out") || strings.Contains(out, "P_30") {
		t.Errorf("forms: got %v\n%s", err, out)
	}

	// year: figures that depend on the revenue are n/a, with a warning
	out, err = run(t, cmdYear, "-c", cfg, "--today", "2027-03-01", "2026")
	if err != nil || !strings.Contains(rowOf(t, out, "= taxable base"), "n/a") ||
		!strings.Contains(rowOf(t, out, "ryczalt 12%"), "n/a") || !strings.Contains(out, "[ WARN ] rates") ||
		!strings.Contains(out, "no NBP rate yet for INV-03") {
		t.Errorf("year: %v\n%s", err, out)
	}

	// ewid --csv and --jpk write nothing; the plain table keeps what it has
	flags := []string{"--csv", "--jpk"}

	for _, flag := range flags {
		out, err = run(t, cmdEwid, "-c", cfg, flag, "2026")
		if err == nil || errors.Is(err, errFailed) || !strings.Contains(err.Error(), "INV-03") || out != "" {
			t.Errorf("ewid %s: got %v, output %q", flag, err, out)
		}
	}

	out, err = run(t, cmdEwid, "-c", cfg, "2026")
	if !errors.Is(err, errFailed) || !strings.Contains(out, "INV-01") || !strings.Contains(out, "INV-03: ") {
		t.Errorf("ewid table: got %v\n%s", err, out)
	}
}

// With 15 February on a Sunday the filing window still opens on the 15th.
func TestYearPITWindowStartsOnThe15th(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2025-06-01"),
		PreferentialUntil: day(t, "2027-12-01")}
	today := day(t, "2026-03-01")
	months, _ := tax.BuildYear(c, nil, nil, 2025, today, testPLN(t, c))

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, nil, 2025, today), months, nil, today))
	if want := "PIT-28 for 2025  filed 2026-02-15 to 2026-04-30"; !strings.Contains(w.b.String(), want) {
		t.Errorf("want %q in:\n%s", want, w.b.String())
	}
}

// A month past its invoice deadline without an invoice counts as without
// revenue and is not assumed. The footnotes of year and forms list only the
// assumed months, and year does not wait for June's invoice.
func TestYearAndFormsAssumeOnlyEstimatedMonths(t *testing.T) {
	cfg := gappedArchive(t)

	out, err := run(t, cmdYear, "-c", cfg, "--today", "2026-11-25", "2026")
	if err != nil || !strings.Contains(out, "* Nov-Dec assumed like Oct; final once the year is invoiced") {
		t.Errorf("year footnote: %v\n%s", err, out)
	}

	if next := rowOf(t, out, "next"); strings.Contains(next, "Jun") {
		t.Errorf("year waits for June's invoice: %q", next)
	}

	out, err = run(t, cmdForms, "-c", cfg, "--today", "2026-11-25", "2026")
	if err != nil || !strings.Contains(out, "* Nov-Dec assumed like Oct; run it again once the year is invoiced") {
		t.Errorf("forms footnote: %v\n%s", err, out)
	}
}

// A year without a health-wage figure shows n/a for what was billed month by
// month, as for everything else that depends on the figure.
func TestYearBilledMonthByMonthWithoutWageFigure(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2025-06-01"),
		PreferentialUntil: day(t, "2027-12-01")}
	today := day(t, "2026-03-01")
	months, _ := tax.BuildYear(c, nil, nil, 2025, today, testPLN(t, c))

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, nil, 2025, today), months, nil, today))

	if row := rowOf(t, w.b.String(), "- billed month by month"); strings.Contains(row, "0.00") || !strings.Contains(row, "n/a") {
		t.Errorf("want n/a: %q", row)
	}
}

// "next" does not wait for the invoice of a month whose deadline has passed:
// June has none, and it counts as a month without revenue.
func TestYearNextSkipsAMissedMonth(t *testing.T) {
	fakeNBPFlat(t)

	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}
	today := day(t, "2026-11-25")
	invs := append(eurInvoices(1, 5), eurInvoices(7, 10)...)

	months, _ := tax.BuildYear(c, invs, nil, 2026, today, testPLN(t, c))

	pays := payInFull(months)

	months, _ = tax.BuildYear(c, invs, pays, 2026, today, testPLN(t, c))

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, pays, 2026, today), months, pays, today))

	if next := rowOf(t, w.b.String(), "next"); !strings.Contains(next, "Nov") || strings.Contains(next, "Jun") {
		t.Errorf("want November next: %q", next)
	}
}

// June's ZUS may still be owed; its invoice is not waited for.
func TestYearNextOwedZUSOfAMissedMonth(t *testing.T) {
	fakeNBPFlat(t)

	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}
	today := day(t, "2026-11-25")
	invs := append(eurInvoices(1, 5), eurInvoices(7, 10)...)

	months, _ := tax.BuildYear(c, invs, nil, 2026, today, testPLN(t, c))

	pays := payInFull(months, time.June)

	months, _ = tax.BuildYear(c, invs, pays, 2026, today, testPLN(t, c))

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, pays, 2026, today), months, pays, today))

	if next := rowOf(t, w.b.String(), "next"); !strings.Contains(next, "Jun") || strings.Contains(next, "once invoiced") {
		t.Errorf("want June's ZUS and no wait for an invoice: %q", next)
	}
}

// Suspended from February: nothing is due for it, nothing is expected, and
// the year's health settlement counts January only.
func TestSuspendedMonthsOweNothing(t *testing.T) {
	fakeNBPFlat(t)
	oldClock := clock
	clock = func() time.Time { return time.Date(2026, 5, 25, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })

	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true, SuspendedFrom: day(t, "2026-02-01")}
	jan := archive.Invoice{Number: "INV-01", Issued: day(t, "2026-02-02"), ServiceEnd: day(t, "2026-01-31"),
		Currency: "EUR", Total: money.Rat(333300)}

	today := day(t, "2026-05-25")
	months, notes := tax.BuildYear(c, []archive.Invoice{jan}, nil, 2026, today, testPLN(t, c))
	if len(notes) > 0 {
		t.Fatal(notes)
	}

	for _, m := range months[1:] {
		if !m.Suspended || m.ZUSDue().Grosze != 0 || m.ZUSOpen() || m.RyczOwed() {
			t.Errorf("%s: want suspended with nothing due, got %+v", m.Start.Format("2006-01"), m)
		}

		if text, level := tax.MonthState(m, today); text != "suspended" || level != tax.SevNone {
			t.Errorf("%s: state %q %v", m.Start.Format("2006-01"), text, level)
		}
	}

	s := tax.SettleYear(c, months, nil, 2026, today)
	if s.Months != 1 || s.HealthMonthly != months[0].Health.Grosze {
		t.Errorf("health settlement counts %d months", s.Months)
	}

	// a suspension that ends: April is its last month, so the business runs again from May
	c.SuspendedUntil = day(t, "2026-04-01")
	months, _ = tax.BuildYear(c, []archive.Invoice{jan}, nil, 2026, today, testPLN(t, c))
	if months[4].Suspended || months[4].ZUSDue().Grosze == 0 {
		t.Errorf("May is not suspended any more: %+v", months[4])
	}

	// suspended all year: no settlement at all
	c = config.Config{Rate: "12", BusinessStart: day(t, "2025-06-01"), SuspendedFrom: day(t, "2026-01-01")}
	months, _ = tax.BuildYear(c, nil, nil, 2026, today, testPLN(t, c))

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, nil, 2026, today), months, nil, today))
	if !strings.Contains(w.b.String(), "no insured month in the year: no settlement") {
		t.Errorf("whole year suspended:\n%s", w.b.String())
	}
}

// The year-end estimate runs its assumed months through the same cumulative
// step as the real ones. The figures are those of gappedArchive on 25 November,
// worked out in TestFormsEstimateFigures: ryczalt 17 598 against a tax of
// 16 528 is an overpayment of 1 070.
func TestYearEstimateFigures(t *testing.T) {
	cfg := gappedArchive(t)

	out, err := run(t, cmdYear, "-c", cfg, "--today", "2026-11-25", "2026")
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"year-end estimate":  "~1 070.00  refund if the rest goes like Oct",
		"= to pay by 20 May": "~1 328.89",
		"= yearly base":      "~141 634.00",
	}

	for label, want := range cases {
		if row := rowOf(t, out, label); !strings.Contains(row, want) {
			t.Errorf("%s: %q lacks %q", label, row, want)
		}
	}
}

// With every month invoiced the footnote says no month is assumed.
func TestYearNoMonthAssumed(t *testing.T) {
	cfg := invoicedYearArchive(t)

	out, err := run(t, cmdYear, "-c", cfg, "--today", "2026-12-31", "2026")
	if err != nil {
		t.Fatal(err)
	}

	want := "* no month assumed, the year is not over yet; final once the year is invoiced"
	if !strings.Contains(out, want) || strings.Contains(out, "none assumed") {
		t.Errorf("want %q:\n%s", want, out)
	}
}

// A result of exactly zero is nothing to pay, not a refund.
func TestYearResultLabelsZeroAsToPay(t *testing.T) {
	v := tax.YearView{Sheet: tax.YearSheet{Revenue: money.Amount{Status: money.Official}}}

	cases := map[int64][2]string{
		1050:  {"= to pay", "10.50"},
		0:     {"= to pay", "0.00"},
		-2000: {"= refund", "20.00"},
	}

	for result, want := range cases {
		if label, value := yearResult(v, "= ", result); label != want[0] || value != want[1] {
			t.Errorf("result %d: got %q %q, want %q %q", result, label, value, want[0], want[1])
		}
	}
}

// The year view shows the half of the health paid that the tax is computed
// from: it is capped at the revenue, 100.00 here against half of 7 807.45.
func TestYearShowsTheHealthHalfDeducted(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01")}
	today := day(t, "2027-03-01")
	months := []tax.Month{{Start: day(t, "2026-01-01"), Revenue: money.Amount{Grosze: 10000, Status: money.Official}, Invoiced: true}}
	pays := []payments.Payment{{PaidOn: day(t, "2026-05-20"), Period: day(t, "2026-04-01"), Kind: "health", Grosze: 780745}}

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, pays, 2026, today), months, pays, today))

	row := rowOf(t, w.b.String(), "- 50% of health ZUS paid")
	if !strings.Contains(row, "-100.00") || !strings.Contains(row, "half of 7 807.45") {
		t.Errorf("want the capped half: %q", row)
	}
}

// A year before the business started is not reported as a year not over.
func TestYearBeforeTheBusinessStarted(t *testing.T) {
	cfg := invoicedYearArchive(t) // business_start=2026-01

	out, err := run(t, cmdYear, "-c", cfg, "--today", "2026-12-31", "2024")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "| no business in 2024: it started 2026-01\n") || strings.Contains(out, "year not over") {
		t.Errorf("want the banner to say the business had not started:\n%s", out)
	}
}

// A deduction of nothing is shown as 0.00, not as -0.00.
func TestYearZeroDeductionHasNoMinus(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01")}
	today := day(t, "2027-03-01")
	months := []tax.Month{{Start: day(t, "2026-01-01"), Revenue: money.Amount{Grosze: 10000, Status: money.Official}, Invoiced: true}}

	w := newReport(nil)
	printYear(w, tax.ViewYear(c, tax.SettleYear(c, months, nil, 2026, today), months, nil, today))

	// no payment is recorded, so each of these deducts nothing
	labels := []string{"- social ZUS paid", "- 50% of health ZUS paid", "- ryczalt already paid"}

	for _, label := range labels {
		row := rowOf(t, w.b.String(), label)
		if !strings.Contains(row, "0.00") || strings.Contains(row, "-0.00") {
			t.Errorf("%s: want 0.00 without a minus: %q", label, row)
		}
	}
}
