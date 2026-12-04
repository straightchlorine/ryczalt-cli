package tax

import (
	"math/big"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
)

func TestZusPhase(t *testing.T) {
	c := config.Config{UlgaUntil: day(t, "2025-11-01"), PreferentialUntil: day(t, "2027-11-01")}
	cases := []struct{ month, want string }{
		{"2025-11-01", "ulga"},
		{"2025-12-01", "preferential"},
		{"2027-11-01", "preferential"},
		{"2027-12-01", "full"},
	}

	for _, tc := range cases {
		if got := zusPhase(c, day(t, tc.month)).String(); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.month, got, tc.want)
		}
	}

	if got := zusPhase(config.Config{}, day(t, "2026-01-01")).String(); got != "full" {
		t.Errorf("no relief configured: got %s", got)
	}
}

func TestMonthRanges(t *testing.T) {
	m := func(s string) time.Time { return day(t, s+"-01") }
	cases := []struct {
		want string
		ms   []time.Time
	}{
		{"Jan-Oct", []time.Time{
			m("2026-01"), m("2026-02"), m("2026-03"), m("2026-04"), m("2026-05"),
			m("2026-06"), m("2026-07"), m("2026-08"), m("2026-09"), m("2026-10"),
		}},
		{"Jan-Mar, May", []time.Time{m("2026-01"), m("2026-02"), m("2026-03"), m("2026-05")}},
		{"Dec 2025-Oct 2026", []time.Time{
			m("2025-12"), m("2026-01"), m("2026-02"), m("2026-03"), m("2026-04"), m("2026-05"),
			m("2026-06"), m("2026-07"), m("2026-08"), m("2026-09"), m("2026-10"),
		}},
		{"Dec 2025, Feb", []time.Time{m("2025-12"), m("2026-02")}},
		{"none", nil},
	}

	for _, tc := range cases {
		if got := MonthRanges(tc.ms, 2026); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

// The base rounds to whole PLN, half up, and the exact tax on it rounds once.
func TestRyczaltOf(t *testing.T) {
	cases := []struct {
		grosze, basisPoints, want int64
		why                       string
	}{
		{1464550, 1200, 175800, "14 645.50 -> 14 646; 12% = 1 757.52 -> 1 758"},
		{1464549, 1200, 175700, "14 645.49 -> 14 645; 12% = 1 757.40 -> 1 757"},
		{1000049, 1250, 125000, "10 000.49 -> 10 000; 12.5% = 1 250.00"},
		{1000050, 1250, 125000, "10 000.50 -> 10 001; 12.5% = 1 250.125 -> 1 250"},
		{1000050, 850, 85000, "10 001; 8.5% = 850.085 -> 850"},
		{1000000, 1700, 170000, "10 000; 17% = 1 700"},
		{10000, 550, 600, "100; 5.5% = 5.50 -> 6, half up"},
		{9949, 550, 500, "99.49 -> 99; 5.5% = 5.445 -> 5"},
		{9950, 550, 600, "99.50 -> 100; 5.5% = 5.50 -> 6"},
		{14700, 850, 1200, "147; 8.5% = 12.495 -> 12"},
		{900, 550, 0, "9; 5.5% = 0.495 -> 0"},
		{-10000, 550, -600, "a negative amount rounds away from zero: -5.50 -> -6"},
		{0, 1200, 0, "nothing"},
		{1000000, 0, 0, "a rate of 0 gives 0"},
	}

	for _, tc := range cases {
		if got := ryczaltOf(tc.grosze, tc.basisPoints); got != tc.want {
			t.Errorf("ryczaltOf(%d, %d) = %d, want %d (%s)", tc.grosze, tc.basisPoints, got, tc.want, tc.why)
		}
	}
}

// 14 645.50 in January: the base is 14 646, so 12% is 1 757.52 and the tax
// 1 758. On the unrounded base it would be 1 757.46, that is 1 757.
func TestBuildYearRyczaltRoundsTheBase(t *testing.T) {
	c := ryczaltConfig(t, "12")
	invs := plnInvoices(1, 1, big.NewRat(1464550, 100))

	months, _ := BuildYear(c, invs, nil, 2026, day(t, "2026-02-10"), flatPLN(c))
	if got := months[0].Ryczalt.Grosze; got != 175800 {
		t.Errorf("January ryczalt %d grosze, want 175800", got)
	}
}

// 10 000.00 in January is taxed at the configured rate: 8.5% is 850, 15% is
// 1 500 and 17% is 1 700. The months assumed like January owe the same, and
// with no payments there are no deductions.
func TestBuildYearRyczaltRates(t *testing.T) {
	cases := []struct {
		rate string
		want int64
	}{
		{"8.5", 85000},
		{"15", 150000},
		{"17", 170000},
	}

	for _, tc := range cases {
		c := ryczaltConfig(t, tc.rate)
		invs := plnInvoices(1, 1, big.NewRat(10000, 1))
		today := day(t, "2027-03-01")

		months, _ := BuildYear(c, invs, nil, 2026, today, flatPLN(c))
		if got := months[0].Ryczalt.Grosze; got != tc.want {
			t.Errorf("%s%%: January ryczalt %d, want %d", tc.rate, got, tc.want)
		}

		if s := SettleYear(c, months, nil, 2026, today); s.Tax != tc.want || s.Base != 1000000 {
			t.Errorf("%s%%: base %d, tax %d, want 1000000 and %d", tc.rate, s.Base, s.Tax, tc.want)
		}

		part, _ := BuildYear(c, invs, nil, 2026, day(t, "2026-02-10"), flatPLN(c))

		ext, _, ok := fullYear(c, part, nil, 2026)
		if !ok {
			t.Fatal("no estimate")
		}

		if got := ext[11].Ryczalt.Grosze; got != tc.want {
			t.Errorf("%s%%: December assumed like January: %d, want %d", tc.rate, got, tc.want)
		}
	}
}

// Suspended months pay no social contributions, so they lower the health
// bracket base by nothing. July's 60 500 PLN of revenue less July's social alone
// is still over the 60 000 line.
func TestBuildYearSuspensionHealthBracket(t *testing.T) {
	c := ryczaltConfig(t, "12")
	c.SuspendedFrom, c.SuspendedUntil = day(t, "2026-01-01"), day(t, "2026-06-01")

	jul := archive.Invoice{Number: "INV-07", Issued: day(t, "2026-08-02"), ServiceEnd: day(t, "2026-07-31"),
		Currency: "EUR", Total: money.Rat(1512500)}
	months, _ := BuildYear(c, []archive.Invoice{jul}, nil, 2026, day(t, "2026-09-25"), flatPLN(c))

	if months[6].bracket != 1 {
		t.Errorf("July: bracket %d, want 1", months[6].bracket)
	}
}

// A month whose ryczalt comes to nothing owes nothing. 1 EUR is 4 PLN, and 12%
// of that rounds to 0 whole zloty, so with its ZUS paid the month is settled.
func TestRyczOwed(t *testing.T) {
	c := ryczaltConfig(t, "12")
	jan := archive.Invoice{Number: "INV-01", Issued: day(t, "2026-02-01"), ServiceEnd: day(t, "2026-01-31"),
		Currency: "EUR", Total: money.Rat(100)}
	today := day(t, "2026-03-01")

	months, _ := BuildYear(c, []archive.Invoice{jan}, nil, 2026, today, flatPLN(c))
	pays := []payments.Payment{
		{ID: "s", PaidOn: day(t, "2026-02-20"), Period: day(t, "2026-01-01"), Kind: "social", Grosze: months[0].Social.Grosze},
		{ID: "h", PaidOn: day(t, "2026-02-20"), Period: day(t, "2026-01-01"), Kind: "health", Grosze: months[0].Health.Grosze},
	}

	months, _ = BuildYear(c, []archive.Invoice{jan}, pays, 2026, today, flatPLN(c))
	if months[0].Ryczalt.Grosze != 0 || months[0].RyczOwed() {
		t.Fatalf("ryczalt %d, owed %v", months[0].Ryczalt.Grosze, months[0].RyczOwed())
	}

	if text, level := MonthState(months[0], today); text != "" || level != SevOK {
		t.Errorf("got %q %v, want a settled month", text, level)
	}

	unknownAmount := Month{Invoiced: true, Ryczalt: money.Amount{Grosze: 0, Status: money.Unknown}}
	if !unknownAmount.RyczOwed() {
		t.Error("an amount not known yet may still be owed")
	}
}

// A part of the ZUS whose amount is unknown stays open until a payment of its
// kind is recorded, whatever the known parts say.
func TestZUSOpen(t *testing.T) {
	official := func(g int64) money.Amount { return money.Amount{Grosze: g, Status: money.Official} }
	start := day(t, "2026-10-01")
	row := func(kind string, g int64) payments.Payment {
		return payments.Payment{PaidOn: day(t, "2026-11-20"), Period: start, Kind: kind, Grosze: g}
	}

	known := Month{Start: start, Social: official(40000), FPFS: noAmount, Health: official(80000)}
	unknownHealth := Month{Start: start, Social: official(40000), FPFS: noAmount, Health: money.Amount{Status: money.Unknown}}
	cases := []struct {
		name string
		m    Month
		pays []payments.Payment
		want bool
	}{
		{"nothing paid", known, nil, true},
		{"only social paid", known, []payments.Payment{row("social", 40000)}, true},
		{"social and health paid", known, []payments.Payment{row("social", 40000), row("health", 80000)}, false},
		{"unknown health, nothing paid", unknownHealth, nil, true},
		{"unknown health, the known part paid", unknownHealth, []payments.Payment{row("social", 40000)}, true},
		{"unknown health, a payment recorded for it", unknownHealth, []payments.Payment{row("social", 40000), row("health", 80000)}, false},
	}

	for _, tc := range cases {
		m := tc.m
		m.recordPayments(tc.pays)

		if got := m.ZUSOpen(); got != tc.want {
			t.Errorf("%s: open %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A month counts as insured from the business start on, unless it is suspended.
func TestInsured(t *testing.T) {
	c := config.Config{
		BusinessStart: day(t, "2026-03-01"),
		SuspendedFrom: day(t, "2026-06-01"), SuspendedUntil: day(t, "2026-07-01"),
	}
	cases := []struct {
		month string
		want  bool
	}{
		{"2026-02-01", false},
		{"2026-03-01", true},
		{"2026-05-01", true},
		{"2026-06-01", false},
		{"2026-07-01", false},
		{"2026-08-01", true},
	}

	for _, tc := range cases {
		if got := insured(c, day(t, tc.month)); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.month, got, tc.want)
		}
	}

	if got := MonthRanges(insuredMonths(c, 2026), 2026); got != "Mar-May, Aug-Dec" {
		t.Errorf("insured months of 2026: %s", got)
	}
}

// The payment is due on the 20th of the next month, or the next working day when that is a day off.
func TestPaymentDue(t *testing.T) {
	cases := []struct {
		start     time.Time
		want, why string
	}{
		{time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), "2026-06-22", "20 June 2026 is a Saturday"},
		{time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), "2026-11-20", "Friday"},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "2027-01-20", "December into January, Wednesday"},
		{time.Date(2019, 5, 1, 0, 0, 0, 0, time.UTC), "2019-06-21", "20 June 2019 is Boze Cialo, a Thursday"},
	}

	for _, c := range cases {
		if got := paymentDue(c.start).Format(time.DateOnly); got != c.want {
			t.Errorf("paymentDue(%s) = %s, want %s (%s)", c.start.Format(time.DateOnly), got, c.want, c.why)
		}
	}
}
