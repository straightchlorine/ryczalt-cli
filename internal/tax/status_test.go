package tax

import (
	"math/big"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// The revenue to date adds the year's months up to the one paid for. A
// suspended month is left out, a missed invoice counts as 0, and an invoice
// not yet due makes the sum unknown.
func TestRevenueToDate(t *testing.T) {
	c := ryczaltConfig(t, "12")
	c.SuspendedFrom, c.SuspendedUntil = day(t, "2026-03-01"), day(t, "2026-03-01")
	today := day(t, "2026-06-10")

	invs := append(plnInvoices(1, 2, big.NewRat(1000, 1)), plnInvoices(3, 3, big.NewRat(500, 1))...)
	months, _ := BuildYear(c, invs, nil, 2026, today, flatPLN(c))

	cases := []struct {
		name  string
		month int // index of the month paid for
		want  money.Amount
	}{
		{"January", 0, money.Amount{Grosze: 100000, Status: money.Official}},
		{"February", 1, money.Amount{Grosze: 200000, Status: money.Official}},
		{"a suspended month is left out", 2, money.Amount{Grosze: 200000, Status: money.Official}},
		{"a missed invoice counts as 0", 3, money.Amount{Grosze: 200000, Status: money.Official}},
		{"an invoice not yet due is unknown", 4, money.Amount{Grosze: 200000, Status: money.Unknown}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := revenueToDate(months, tc.month, 2026)
			if got == nil || *got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A month carried over from last year has no revenue to date, because only
// last year's open months are in the view.
func TestRevenueToDateOfAnEarlierYear(t *testing.T) {
	c := ryczaltConfig(t, "12")
	months, _ := BuildYear(c, plnInvoices(1, 2, big.NewRat(1000, 1)), nil, 2026, day(t, "2027-01-05"), flatPLN(c))

	v := StatusOf(c, 2027, day(t, "2027-01-05"), months)
	if v.Pay == nil {
		t.Fatal("want a next payment")
	}

	if v.Pay.RevenueToDate != nil {
		t.Errorf("got %v, want none", *v.Pay.RevenueToDate)
	}
}

// The next payment carries the revenue to date of its month.
func TestStatusOfNextPaymentRevenueToDate(t *testing.T) {
	c := ryczaltConfig(t, "12")
	today := day(t, "2026-03-10")
	months, _ := BuildYear(c, plnInvoices(1, 2, big.NewRat(1000, 1)), nil, 2026, today, flatPLN(c))

	v := StatusOf(c, 2026, today, months)
	if v.Pay == nil || v.Pay.RevenueToDate == nil {
		t.Fatalf("got %+v, want a revenue to date", v.Pay)
	}

	if want := (money.Amount{Grosze: 100000, Status: money.Official}); *v.Pay.RevenueToDate != want {
		t.Errorf("got %v, want %v", *v.Pay.RevenueToDate, want)
	}
}
