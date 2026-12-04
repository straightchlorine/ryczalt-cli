package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// The same whole year as TestPrintYearOfCompleteYear, worked out by hand there.
func TestPrintFormsOfCompleteYear(t *testing.T) {
	fakeNBPFlat(t)
	oldClock := clock
	clock = func() time.Time { return time.Date(2027, 3, 1, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })

	invs := eurInvoices(1, 12)

	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}
	today := day(t, "2027-03-01")

	months, _ := tax.BuildYear(c, invs, nil, 2026, today, testPLN(t, c))
	pays := payInFull(months)

	months, _ = tax.BuildYear(c, invs, pays, 2026, today, testPLN(t, c))
	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, tax.SettleYear(c, months, pays, 2026, today), months, nil))

	out := w.b.String()
	for _, want := range []string{
		"P_30     revenue, own business, 12%            159 984.00",
		"P_98     social contributions paid               5 017.98",
		"P_105    health contributions (art. 11 1a)       3 903.73  50% of 7 807.46 paid",
		"P_202    tax base, 12%                         151 062.00",
		"P_232    ryczalt due                            18 127.00",
		"P_236    ryczalt paid                           19 198.00",
		"P_238    overpayment                             1 071.00",
		"23       annual base                           110 743.68  12 x 9 228.64",
		"24       annual contribution                     9 966.93  9% of field 23",
		"26       to pay                                  1 328.89",
		"P_239-50 ryczalt computed per month (Q)",
		formLine("P_57", "revenue together, 12%", "159 984.00"),
		formLine("P_63", "revenue together", "159 984.00"),
		formLine("P_137", "revenue after deductions, 12%", "151 062.29"),
		formLine("P_217", "ryczalt 12%", "18 127.00"),
		formLine("01", "settlement year", "2026"),
		formLine("21", "taxation form: ryczalt", "X"),
		formLine("22", "revenue", "154 966.02") + "  less social ZUS paid",
		formLine("25", "monthly contributions, sum", "8 638.04"),
		formLine("28", "to pay, together", "1 328.89"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("forms lack %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, "~") {
		t.Error("a complete year shows no estimate")
	}
}

// formLine is a field of a form as printField lays it out, without its note.
func formLine(no, label, value string) string {
	return fmt.Sprintf("  %-9s%-34s%14s", no, label, value)
}

// While the year runs, the figures are those of the year as it is expected to
// end, each with a ~. 2026 on 25 November, June not invoiced, November and
// December assumed like October. By hand:
//   - revenue 11 x 13 332.00 = 146 652.00 (June counts as without revenue)
//   - social paid in 2026: January..November's, 11 x 456.18 = 5 017.98
//   - health paid in 2026: 4 x 498.35 + 7 x 830.58 = 7 807.46, half 3 903.73
//   - base 146 652.00 - 8 921.71 = 137 730.29 -> 137 730; 12% = 16 527.60 -> 16 528
//   - ryczalt from 1 January: 12% of 146 652 = 17 598.24 -> 17 598 over the
//     year, each month the difference to the month before (November 1 599)
//   - overpayment 17 598 - 16 528 = 1 070
//   - health: 146 652.00 - 5 017.98 = 141 634.02, bracket 60k-300k: 9% of
//     12 x 9 228.64 = 110 743.68 is 9 966.93, less the 8 638.04 billed month by month,
//     top-up 1 328.89
func TestFormsEstimateFigures(t *testing.T) {
	cfg := gappedArchive(t)

	out, err := run(t, cmdForms, "-c", cfg, "--today", "2026-11-25", "2026")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		formLine("P_30", "revenue, own business, 12%", "~146 652.00"),
		formLine("P_57", "revenue together, 12%", "~146 652.00"),
		formLine("P_98", "social contributions paid", "~5 017.98"),
		formLine("P_105", "health contributions (art. 11 1a)", "~3 903.73"),
		formLine("P_137", "revenue after deductions, 12%", "~137 730.29"),
		formLine("P_202", "tax base, 12%", "~137 730.00"),
		formLine("P_232", "ryczalt due", "~16 528.00"),
		formLine("P_236", "ryczalt paid", "~17 598.00"),
		formLine("P_238", "overpayment", "~1 070.00"),
		formLine("22", "revenue", "~141 634.02"),
		formLine("26", "to pay", "~1 328.89"),
		"Oct 1 600, Nov 1 599, Dec 1 600",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("forms lack %q:\n%s", want, out)
		}
	}
}

// With every month invoiced the year is still an estimate until it is over,
// and the footnote does not say "none assumed".
func TestFormsNoMonthAssumed(t *testing.T) {
	cfg := invoicedYearArchive(t)

	out, err := run(t, cmdForms, "-c", cfg, "--today", "2026-12-31", "2026")
	if err != nil {
		t.Fatal(err)
	}

	want := "* no month assumed, the year is not over yet; run it again once the year is invoiced"
	if !strings.Contains(out, want) || strings.Contains(out, "none assumed") {
		t.Errorf("want %q:\n%s", want, out)
	}
}

// Part Q is twelve fields, also when the year ends early because the
// business is suspended from November.
func TestFormsPartQTwelveMonths(t *testing.T) {
	fakeNBPFlat(t)
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true, SuspendedFrom: day(t, "2026-11-01")}
	today := day(t, "2026-11-25")

	invs := eurInvoices(1, 10)

	months, _ := tax.BuildYear(c, invs, nil, 2026, today, testPLN(t, c))
	s := tax.SettleYear(c, months, nil, 2026, today)
	if !s.Complete {
		t.Fatal("the year is complete")
	}

	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, s, months, nil))
	if want := "Nov 0, Dec 0"; !strings.Contains(w.b.String(), want) {
		t.Errorf("part Q lacks %q:\n%s", want, w.b.String())
	}
}

func formsConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}
}

// Part Q is the ryczalt the program computed for each month, paid or not:
// three invoiced months and no payment at all still fill it.
func TestFormsPartQIsComputed(t *testing.T) {
	fakeNBPFlat(t)
	c := formsConfig(t)
	today := day(t, "2026-04-25")
	months, _ := tax.BuildYear(c, eurInvoices(1, 3), nil, 2026, today, testPLN(t, c))

	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, tax.SettleYear(c, months, nil, 2026, today), months, nil))

	out := w.b.String()
	if want := "Jan 1 600, Feb 1 600, Mar 1 600, Apr 0, May 0"; !strings.Contains(out, want) {
		t.Errorf("part Q lacks %q:\n%s", want, out)
	}
	if !strings.Contains(out, "P_236    ryczalt paid                                0.00") {
		t.Errorf("P_236 stays the payments recorded:\n%s", out)
	}
}

// A year the rules have no health wage for: the fields that need it are n/a,
// not 0.00 as if final, and a warning names the missing figure.
func TestFormsYearWithoutHealthWage(t *testing.T) {
	c := formsConfig(t)
	c.BusinessStart = day(t, "2025-06-01")
	today := day(t, "2026-03-01")
	months, _ := tax.BuildYear(c, nil, nil, 2025, today, testPLN(t, c))

	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, tax.SettleYear(c, months, nil, 2025, today), months, nil))

	out := w.b.String()
	for _, no := range []string{"23", "24", "25", "26/27", "28/29"} {
		if !regexp.MustCompile(`(?m)^  ` + no + ` .* n/a$`).MatchString(out) {
			t.Errorf("field %s must be n/a:\n%s", no, out)
		}
	}

	if !strings.Contains(out, "[ WARN ] no 2025 figure for the average wage (health_wage)") {
		t.Errorf("want a warning naming the missing figure:\n%s", out)
	}
}

// With nothing invoiced yet no estimate can be made, and the year is not "complete".
func TestFormsNothingInvoicedYet(t *testing.T) {
	c := formsConfig(t)
	today := day(t, "2026-06-15")
	months, _ := tax.BuildYear(c, nil, nil, 2026, today, testPLN(t, c))

	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, tax.SettleYear(c, months, nil, 2026, today), months, nil))

	out := w.b.String()
	if !strings.Contains(out, "| nothing invoiced yet") || strings.Contains(out, "the year is complete") {
		t.Errorf("want the state to say nothing is invoiced:\n%s", out)
	}
}

// PIT-28(28) is the form for tax year 2026. For another year the heading does
// not claim it, and a warning says the field numbers are those of 2026. The
// window opens on 15 February even when that is a Sunday, as in 2026.
func TestFormsOtherYearsFormAndWindow(t *testing.T) {
	c := formsConfig(t)
	c.BusinessStart = day(t, "2025-06-01")

	for _, year := range []int{2025, 2026} {
		today := day(t, "2027-03-01")
		months, _ := tax.BuildYear(c, nil, nil, year, today, testPLN(t, c))

		w := newReport(nil)
		printForms(w, today, tax.ViewForms(c, tax.SettleYear(c, months, nil, year, today), months, nil))

		out, warned := w.b.String(), "[ WARN ] the field numbers are those of PIT-28(28), the form for tax year 2026"
		if year == 2025 {
			if !strings.Contains(out, "\nPIT-28  file 2026-02-15 to 2026-04-30") || !strings.Contains(out, warned) {
				t.Errorf("2025: want PIT-28 from the 15th and the warning:\n%s", out)
			}
			continue
		}

		if !strings.Contains(out, "\nPIT-28(28)  file 2027-02-15 to 2027-04-30") || strings.Contains(out, warned) {
			t.Errorf("2026: want PIT-28(28) and no warning:\n%s", out)
		}
	}
}

// With no social or health payment recorded for the year, forms says so, as ryczalt year does.
func TestFormsWarnsWithoutPayments(t *testing.T) {
	cfg := unratedArchive(t)
	fakeNBPFlat(t) // replaces the failing server, so every rate is available

	out, err := run(t, cmdForms, "-c", cfg, "--today", "2027-03-01", "2026")
	if err != nil || !strings.Contains(out, "no social or health contribution recorded as paid in 2026") {
		t.Errorf("forms: %v\n%s", err, out)
	}
}

// A year before the business started says what ryczalt year says, not that
// nothing is invoiced yet.
func TestFormsBeforeTheBusinessStarted(t *testing.T) {
	c := formsConfig(t)
	c.BusinessStart = day(t, "2026-01-01")
	today := day(t, "2026-12-31")
	months, _ := tax.BuildYear(c, nil, nil, 2024, today, testPLN(t, c))

	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, tax.SettleYear(c, months, nil, 2024, today), months, nil))

	out := w.b.String()
	if !strings.Contains(out, "| no business in 2024: it started 2026-01\n") || strings.Contains(out, "nothing invoiced yet") {
		t.Errorf("want the state to say the business had not started:\n%s", out)
	}
}

// A result of exactly zero is nothing to pay: the to-pay field shows 0.00, as
// ryczalt year does, and there is no overpayment field.
func TestFormsZeroResultIsToPay(t *testing.T) {
	c := formsConfig(t)
	today := day(t, "2027-03-01")

	w := newReport(nil)
	printForms(w, today, tax.ViewForms(c, tax.YearSheet{Year: 2026, Complete: true}, nil, nil))

	out := w.b.String()
	if !regexp.MustCompile(`(?m)^  P_237 +ryczalt to pay +0\.00 `).MatchString(out) || strings.Contains(out, "P_238") {
		t.Errorf("want P_237 with 0.00 and no P_238:\n%s", out)
	}
}
