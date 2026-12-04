package rules

import (
	"fmt"
	"math/big"
	"slices"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// Phase is where a month stands in the social contribution schedule of a
// new business.
type Phase int

const (
	// PhaseUlga is ulga na start: no social contribution.
	PhaseUlga Phase = iota
	// PhasePreferential is the preferential base.
	PhasePreferential
	// PhaseFull is the full base.
	PhaseFull
)

// String is the phase as the status line words it.
func (p Phase) String() string { return [...]string{"ulga", "preferential", "full"}[p] }

// RyczaltRates are the rates of art. 12 ust. 1 ustawy o zryczałtowanym
// podatku, in percent, in the order of the register's columns.
var RyczaltRates = []string{"17", "15", "14", "12.5", "12", "10", "8.5", "5.5", "3"}

// RateBasisPoints is a ryczałt rate such as "12.5" in hundredths of a
// percent, 1250. rate comes from a checked config, so a rate that is not one
// of RyczaltRates is a bug and panics rather than taxing at 0%.
func RateBasisPoints(rate string) int64 {
	if !slices.Contains(RyczaltRates, rate) {
		panic(fmt.Sprintf("RateBasisPoints: unknown ryczałt rate %q", rate))
	}

	r, _ := new(big.Rat).SetString(rate)
	return new(big.Rat).Mul(r, big.NewRat(100, 1)).Num().Int64()
}

// HealthThresholds are the yearly revenue limits of the health brackets
// (ustawa o świadczeniach opieki zdrowotnej, art. 81 ust. 2f), in grosze.
var HealthThresholds = [2]int64{60_000_00, 300_000_00}

// HealthBracket is the bracket, 0, 1 or 2, that a year's health base in grosze
// falls into: up to HealthThresholds[0], up to HealthThresholds[1], above.
func HealthBracket(base int64) int {
	bracket := 0
	for bracket < 2 && base > HealthThresholds[bracket] {
		bracket++
	}

	return bracket
}

// BracketName is the name of health bracket 0, 1 or 2; any other bracket panics.
func BracketName(b int) string { return [...]string{"up to 60k", "60k-300k", "above 300k"}[b] }

// Contribution rates. The social ones are fixed by ustawa o systemie
// ubezpieczeń społecznych, art. 22. None of them is a yearly figure of the
// rules table.
var (
	rateEmerytalna = big.NewRat(1952, 10000)
	rateRentowa    = big.NewRat(800, 10000)
	rateWypadkowa  = big.NewRat(167, 10000) // payers with up to 9 insured
	rateChorobowa  = big.NewRat(245, 10000) // voluntary for the self-employed
	rateFPFS       = big.NewRat(245, 10000) // Fundusz Pracy 1.00% + Fundusz Solidarnościowy 1.45%
	RateHealth     = big.NewRat(9, 100)     // the health contribution, 9% of its base
)

// contribution rounds the base to grosze, then each rate's contribution,
// the way ZUS computes them.
func contribution(base *big.Rat, rates ...*big.Rat) int64 {
	b := money.Rat(money.RoundGrosze(base))
	var sum int64
	for _, r := range rates {
		sum += money.RoundGrosze(new(big.Rat).Mul(b, r))
	}

	return sum
}

// healthShares are the ryczałt health bases by yearly revenue, as shares of
// health_wage: up to 60 000 PLN, up to 300 000 PLN, above (ustawa o
// świadczeniach opieki zdrowotnej, art. 81 ust. 2f; the yearly bases are
// in ust. 2e, the reduction of revenue by contributions in ust. 2g).
var healthShares = []*big.Rat{big.NewRat(60, 100), big.NewRat(100, 100), big.NewRat(180, 100)}

// HealthBase is the monthly ryczałt health base for bracket 0, 1 or 2, in
// grosze: 60, 100 or 180% of the year's health_wage. It is unknown when the
// table has no health_wage for the year.
func HealthBase(year, bracket int) money.Amount {
	w, st := Lookup(year, "health_wage")
	if st == money.Unknown {
		return money.Amount{}
	}

	return money.Amount{Grosze: money.RoundGrosze(new(big.Rat).Mul(w, healthShares[bracket])), Status: st}
}

// HealthMonthly is the monthly ryczałt health contribution for bracket 0, 1
// or 2. It is unknown when HealthBase is.
func HealthMonthly(year, bracket int) money.Amount {
	b := HealthBase(year, bracket)
	if b.Status == money.Unknown {
		return b
	}

	return money.Amount{Grosze: contribution(money.Rat(b.Grosze), RateHealth), Status: b.Status}
}

// Sickness says whether the voluntary sickness insurance (chorobowa) is paid.
type Sickness bool

const (
	// WithoutChorobowa leaves out the voluntary sickness insurance.
	WithoutChorobowa Sickness = false
	// WithChorobowa pays the voluntary sickness insurance.
	WithChorobowa Sickness = true
)

// SocialMonthly is the social contribution in the preferential or the full
// phase; none is due during ulga na start. fpfs is Fundusz Pracy and Fundusz
// Solidarnościowy, due only in the full phase and kept apart because it is not
// deducted from revenue. Both are unknown when the table lacks the year's wage.
func SocialMonthly(year int, ph Phase, chorobowa Sickness) (social, fpfs money.Amount) {
	if ph == PhaseUlga {
		return money.Amount{Grosze: 0, Status: money.Official}, money.Amount{Grosze: 0, Status: money.Official}
	}

	key, share := "forecast_wage", big.NewRat(60, 100)
	if ph == PhasePreferential {
		key, share = "minimum_wage", big.NewRat(30, 100)
	}

	w, st := Lookup(year, key)
	if st == money.Unknown {
		return money.Amount{}, money.Amount{}
	}

	base := new(big.Rat).Mul(w, share)
	rates := []*big.Rat{rateEmerytalna, rateRentowa, rateWypadkowa}
	if chorobowa {
		rates = append(rates, rateChorobowa)
	}

	social, fpfs = money.Amount{Grosze: contribution(base, rates...), Status: st}, money.Amount{Grosze: 0, Status: st}
	if ph == PhaseFull {
		fpfs.Grosze = contribution(base, rateFPFS)
	}

	return social, fpfs
}
