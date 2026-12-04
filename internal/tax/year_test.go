package tax

import (
	"math/big"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
)

// Deductions larger than the revenue are capped at it, so the base is zero.
func TestSettleYearDeductionsCapped(t *testing.T) {
	c := config.Config{Rate: "12"}
	months := []Month{{Start: day(t, "2026-01-01"), Revenue: money.Amount{Grosze: 10000, Status: money.Official}, Invoiced: true}}
	pays := []payments.Payment{{PaidOn: day(t, "2026-01-20"), Period: day(t, "2025-12-01"), Kind: "social", Grosze: 50000}}

	if s := SettleYear(c, months, pays, 2026, day(t, "2027-03-01")); s.deductions != 10000 || s.Base != 0 || s.Tax != 0 {
		t.Errorf("deductions %d base %d tax %d", s.deductions, s.Base, s.Tax)
	}
}

// 62 000.00 of revenue and 2 500.00 of social paid: the base of the yearly
// bracket is 59 500.00, under the 60 000 line. Without the social paid it is
// over it.
func TestSettleYearBracketUsesRevenueLessSocial(t *testing.T) {
	c := ryczaltConfig(t, "12")
	months := []Month{{Start: day(t, "2026-01-01"), Revenue: money.Amount{Grosze: 6200000, Status: money.Official}, Invoiced: true}}
	social := []payments.Payment{{PaidOn: day(t, "2026-05-20"), Period: day(t, "2026-04-01"), Kind: "social", Grosze: 250000}}
	today := day(t, "2027-03-01")

	s := SettleYear(c, months, social, 2026, today)
	if s.HealthBase != 5950000 || s.Bracket != 0 {
		t.Errorf("with social paid: base %d, bracket %d, want 5950000 and 0", s.HealthBase, s.Bracket)
	}

	s = SettleYear(c, months, nil, 2026, today)
	if s.HealthBase != 6200000 || s.Bracket != 1 {
		t.Errorf("without: base %d, bracket %d, want 6200000 and 1", s.HealthBase, s.Bracket)
	}
}

// A year with only corrections has negative revenue: the base is -105.00 and
// 12% of it is -12.60. The tax rounds away from zero to -13.00, mirroring a
// positive amount.
func TestSettleYearNegativeRevenue(t *testing.T) {
	c := ryczaltConfig(t, "12")
	months := []Month{{Start: day(t, "2026-01-01"), Revenue: money.Amount{Grosze: -10500, Status: money.Official}, Invoiced: true}}

	s := SettleYear(c, months, nil, 2026, day(t, "2027-03-01"))

	if s.Base != -10500 || s.Tax != -1300 {
		t.Errorf("base %d, tax %d, want -10500 and -1300", s.Base, s.Tax)
	}
}

// Half of the health paid rounds up: half of 7 807.45 is 3 903.725, so 3 903.73.
// The deduction and PIT-28 field P_105 show that one figure. It is capped at
// the revenue.
func TestSettleYearHealthHalf(t *testing.T) {
	c := ryczaltConfig(t, "12")
	pays := []payments.Payment{{PaidOn: day(t, "2026-05-20"), Period: day(t, "2026-04-01"), Kind: "health", Grosze: 780745}}
	today := day(t, "2027-03-01")

	months := []Month{{Start: day(t, "2026-01-01"), Revenue: money.Amount{Grosze: 10000000, Status: money.Official}, Invoiced: true}}
	s := SettleYear(c, months, pays, 2026, today)

	if s.HealthHalf != 390373 || s.deductions != 390373 {
		t.Errorf("half %d, deductions %d, want 390373", s.HealthHalf, s.deductions)
	}

	var p105 FormField
	for _, f := range ViewForms(c, s, months, nil).PIT.Fields {
		if f.No == "P_105" {
			p105 = f
		}
	}

	if p105.Value != "3 903.73" || p105.Note != "50% of 7 807.45 paid" {
		t.Errorf("P_105 %q, note %q", p105.Value, p105.Note)
	}

	// 100.00 of revenue: the half, 3 903.73, is capped at it
	months[0].Revenue.Grosze = 10000
	s = SettleYear(c, months, pays, 2026, today)

	if s.HealthHalf != 10000 || s.Base != 0 {
		t.Errorf("capped: half %d, base %d, want 10000 and 0", s.HealthHalf, s.Base)
	}
}

// With ten months invoiced and paid, the estimate assumes the last two bring
// what October did and are paid in full on their deadlines.
func TestFullYearAssumed(t *testing.T) {
	var invs []archive.Invoice
	for m := 1; m <= 10; m++ {
		start := time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		invs = append(invs, archive.Invoice{Number: start.Format("INV-2006-01"), Issued: start.AddDate(0, 1, 0),
			ServiceEnd: start.AddDate(0, 1, -1), Currency: "EUR", Total: money.Rat(333300)})
	}

	c := ryczaltConfig(t, "12")
	months, _ := BuildYear(c, invs, nil, 2026, day(t, "2026-11-25"), flatPLN(c))

	var pays []payments.Payment
	for _, m := range months[:10] {
		for kind, g := range map[string]int64{"social": m.Social.Grosze, "health": m.Health.Grosze, "ryczalt": m.Ryczalt.Grosze} {
			pays = append(pays, payments.Payment{PaidOn: m.Due, Period: m.Start, Kind: kind, Grosze: g})
		}
	}

	ext, extPays, ok := fullYear(c, months, pays, 2026)
	if !ok || len(ext) != 12 {
		t.Fatalf("got %d months", len(ext))
	}

	// the same whole year as TestSettleYear in cmd/ryczalt/year_test.go, so the same results
	est := SettleYear(c, ext, extPays, 2026, day(t, "2026-12-31"))
	if est.Result != -107100 || est.HealthSettle != 132889 || est.Months != 12 {
		t.Errorf("estimate: result %d, health %d, months %d", est.Result, est.HealthSettle, est.Months)
	}
}

// Six invoices of 1 004.40, with the other six months assumed like June, give
// the year that twelve such invoices give. By hand, the ryczałt from 1 January
// after each month (revenue to whole PLN, 12%, whole PLN) and its difference
// from the month before:
//
//	Jan 1 004 -> 120.48 -> 120        Jul 7 031 -> 843.72 -> 844  (121)
//	Feb 2 009 -> 241.08 -> 241 (121)  Aug 8 035 -> 964.20 -> 964  (120)
//	Mar 3 013 -> 361.56 -> 362 (121)  Sep 9 040 -> 1 084.80 -> 1 085 (121)
//	Apr 4 018 -> 482.16 -> 482 (120)  Oct 10 044 -> 1 205.28 -> 1 205 (120)
//	May 5 022 -> 602.64 -> 603 (121)  Nov 11 048 -> 1 325.76 -> 1 326 (121)
//	Jun 6 026 -> 723.12 -> 723 (120)  Dec 12 053 -> 1 446.36 -> 1 446 (120)
func TestFullYear(t *testing.T) {
	c := ryczaltConfig(t, "12")
	total := big.NewRat(100440, 100)
	want := []int64{120, 121, 121, 120, 121, 120, 121, 120, 121, 120, 121, 120}

	real, _ := BuildYear(c, plnInvoices(1, 12, total), nil, 2026, day(t, "2026-12-31"), flatPLN(c))
	part, _ := BuildYear(c, plnInvoices(1, 6, total), nil, 2026, day(t, "2026-07-10"), flatPLN(c))

	ext, extPays, ok := fullYear(c, part, nil, 2026)
	if !ok || len(ext) != 12 || len(real) != 12 {
		t.Fatalf("estimate ok %v with %d months, real year with %d", ok, len(ext), len(real))
	}

	for i, w := range want {
		if real[i].Ryczalt.Grosze != w*100 || ext[i].Ryczalt.Grosze != w*100 {
			t.Errorf("month %d: real %d, estimate %d, want %d", i+1, real[i].Ryczalt.Grosze, ext[i].Ryczalt.Grosze, w*100)
		}
	}

	// the advances add up to the tax without deductions: 12 053 x 12% = 1 446.36, so 1 446
	est := SettleYear(c, ext, extPays, 2026, day(t, "2026-12-31"))
	if est.Advances != 144600 || est.Revenue.Grosze != 1205280 {
		t.Errorf("estimate: advances %d, revenue %d, want 144600 and 1205280", est.Advances, est.Revenue.Grosze)
	}
}

// 10 000 PLN invoiced in each of January to June: the assumed months take the
// health bracket from the running revenue, as real months do. July's revenue
// less the social contributions is over 60 000, so July to December are billed
// the bracket 1 amount, as in a year invoiced in all twelve months.
func TestFullYearHealthBracket(t *testing.T) {
	c := ryczaltConfig(t, "12")
	total := big.NewRat(10000, 1)

	real, _ := BuildYear(c, plnInvoices(1, 12, total), nil, 2026, day(t, "2026-12-31"), flatPLN(c))
	part, _ := BuildYear(c, plnInvoices(1, 6, total), nil, 2026, day(t, "2026-07-10"), flatPLN(c))

	ext, _, ok := fullYear(c, part, nil, 2026)
	if !ok || len(ext) != 12 {
		t.Fatalf("estimate ok %v with %d months", ok, len(ext))
	}

	for i := 6; i < 12; i++ {
		if ext[i].bracket != real[i].bracket || ext[i].Health != real[i].Health {
			t.Errorf("month %d: estimate bracket %d health %+v, real bracket %d health %+v",
				i+1, ext[i].bracket, ext[i].Health, real[i].bracket, real[i].Health)
		}
	}

	if ext[6].bracket != 1 || ext[6].Health.Grosze != 83058 {
		t.Errorf("July: bracket %d, health %d, want 1 and 83058", ext[6].bracket, ext[6].Health.Grosze)
	}
}

// A month still without an invoice after the invoice deadline counts as a month
// without revenue. The year is then complete, and a finding says so.
func TestMonthWithoutInvoiceEndsTheEstimate(t *testing.T) {
	c := ryczaltConfig(t, "12")
	invs := eurInvoices(1, 11) // no December invoice

	// 15 January 2027 is a Friday: on the 15th itself December can still be invoiced
	months, _ := BuildYear(c, invs, nil, 2026, day(t, "2027-01-15"), flatPLN(c))
	if s := SettleYear(c, months, nil, 2026, day(t, "2027-01-15")); s.Complete || len(s.idle) != 0 {
		t.Errorf("on the deadline: complete %v, idle %v", s.Complete, s.idle)
	}

	today := day(t, "2027-01-16")
	months, _ = BuildYear(c, invs, nil, 2026, today, flatPLN(c))
	s := SettleYear(c, months, nil, 2026, today)
	if !s.Complete || len(s.idle) != 1 || s.idle[0] != day(t, "2026-12-01") {
		t.Fatalf("after the deadline: complete %v, idle %v", s.Complete, s.idle)
	}

	found := SheetFindings(c, s, nil)
	if len(found) == 0 || !strings.Contains(found[0].Text, "no invoice for Dec") ||
		!strings.Contains(found[0].Text, "month without revenue") {
		t.Errorf("want a warning naming December, got %v", found)
	}

	// a year under way: the month that missed its deadline is not filled in
	// with the last invoiced month's revenue
	invs = append(eurInvoices(1, 5), eurInvoices(7, 10)...) // no June invoice
	months, _ = BuildYear(c, invs, nil, 2026, day(t, "2026-11-25"), flatPLN(c))
	ext, _, ok := fullYear(c, months, nil, 2026)
	if !ok || ext[5].Invoiced || ext[5].Revenue.Grosze != 0 || !ext[10].Invoiced {
		t.Errorf("June %+v, November %+v", ext[5], ext[10])
	}
}

// The footnote of an estimate names the months it assumes, or says there are
// none.
func TestYearEstimateAssumption(t *testing.T) {
	m := func(s string) time.Time { return day(t, s) }

	e := YearEstimate{Assumed: []time.Time{m("2026-11-01"), m("2026-12-01")}, Like: "Oct"}
	if got := e.Assumption(2026); got != "Nov-Dec assumed like Oct" {
		t.Errorf("got %q", got)
	}

	e = YearEstimate{Like: "Dec"}
	if got := e.Assumption(2026); got != "no month assumed, the year is not over yet" {
		t.Errorf("got %q", got)
	}
}

// 30 April 2023 is a Sunday and 1 and 3 May are holidays, so the PIT-28 deadline
// is Tuesday 2 May. 20 May 2023 is a Saturday, so the health settlement is due on Monday the 22nd.
func TestYearEndDates(t *testing.T) {
	cases := []struct {
		year int
		want YearEnd
	}{
		{2022, YearEnd{PITFrom: day(t, "2023-02-15"), PITTo: day(t, "2023-05-02"), HealthBy: day(t, "2023-05-22")}},
		{2025, YearEnd{PITFrom: day(t, "2026-02-15"), PITTo: day(t, "2026-04-30"), HealthBy: day(t, "2026-05-20")}},
	}

	for _, c := range cases {
		if got := YearEndDates(c.year); got != c.want {
			t.Errorf("%d: got %+v, want %+v", c.year, got, c.want)
		}
	}
}

func TestSettledYear(t *testing.T) {
	cases := []struct {
		today string
		want  int
	}{
		{"2027-01-01", 2026},
		{"2027-05-31", 2026},
		{"2027-06-01", 2027},
		{"2027-12-31", 2027},
	}

	for _, c := range cases {
		if got := SettledYear(day(t, c.today)); got != c.want {
			t.Errorf("on %s: got %d, want %d", c.today, got, c.want)
		}
	}
}
