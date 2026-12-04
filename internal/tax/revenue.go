package tax

import (
	"math/big"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
)

// RevenueDate is the day revenue arises
// (art. 14 ust. 1c and 1e ustawy o PIT,
// applied to ryczałt by art. 6 ust. 1 ustawy o zryczałtowanym podatku).
// Under basis "service" an invoice issued before its service ends counts on
// the day it was issued. Otherwise the day is the end of the service. The
// basis comes from a checked config; any value other than "service" is
// treated as "period_end".
//
// NOTE: since under "service" an earlier payment would also count, payments
// from the client are not recorded yet.
func RevenueDate(basis string, inv archive.Invoice) time.Time {
	if basis == "service" && inv.Issued.Before(inv.ServiceEnd) {
		return inv.Issued
	}
	return inv.ServiceEnd
}

// RateFunc looks up the NBP rate that applies to revenue in a currency on a day.
// The returned Mid must be a positive decimal, or RevenuePLN panics.
type RateFunc func(currency string, revenue time.Time) (nbp.Rate, error)

// PLNFunc looks up an invoice's revenue in grosze and the NBP rate it was
// converted at, which is the zero rate for an invoice in PLN. The month and
// year computation takes one so that it does no I/O.
type PLNFunc func(inv archive.Invoice) (int64, nbp.Rate, error)

// RevenuePLN is the invoice's revenue in grosze: its total, converted at the
// NBP rate that the rate function returns for the revenue date, unless it is
// already in PLN.
func RevenuePLN(inv archive.Invoice, basis string, rate RateFunc) (int64, nbp.Rate, error) {
	if inv.Currency == "PLN" {
		return money.RoundGrosze(inv.Total), nbp.Rate{}, nil
	}

	r, err := rate(inv.Currency, RevenueDate(basis, inv))
	if err != nil {
		return 0, r, err
	}

	mid, _ := new(big.Rat).SetString(r.Mid) // RateFunc promises a valid Mid
	return money.RoundGrosze(new(big.Rat).Mul(inv.Total, mid)), r, nil
}
