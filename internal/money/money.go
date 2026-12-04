// Package money holds amounts in grosze with a status that says how far they
// can be trusted, and the rounding, printing and parsing of PLN. It knows no
// tax rules and no configuration.
package money

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Status says how far a value can be trusted.
// A derived amount takes the weakest status among its inputs.
type Status int

const (
	Unknown  Status = iota // not published yet; dependent amounts are n/a
	Forecast               // from a draft or projection; printed with ~
	Official               // published in law or by GUS/ZUS
)

// String is the status as a word: unknown, forecast or official.
func (s Status) String() string { return [...]string{"unknown", "forecast", "official"}[s] }

// Amount is a sum in grosze with the status of the rules behind it.
type Amount struct {
	Grosze int64  // the sum, in grosze
	Status Status // how far the sum can be trusted
}

// Plus is the sum of two amounts, as sure as the weaker of them.
func (a Amount) Plus(b Amount) Amount {
	return Amount{a.Grosze + b.Grosze, min(a.Status, b.Status)}
}

// RoundGrosze rounds a PLN amount to grosze, halves away from zero.
func RoundGrosze(pln *big.Rat) int64 {
	g := new(big.Rat).Mul(new(big.Rat).Abs(pln), big.NewRat(100, 1))
	g.Add(g, big.NewRat(1, 2))
	n := new(big.Int).Quo(g.Num(), g.Denom()).Int64()
	if pln.Sign() < 0 {
		return -n
	}

	return n
}

// Rat is g grosze as złoty, exactly.
func Rat(g int64) *big.Rat { return big.NewRat(g, 100) }

// WholePLN rounds grosze to whole złoty, halves away from zero (Ordynacja
// podatkowa art. 63 § 1), for tax bases and tax.
func WholePLN(g int64) int64 {
	if g < 0 {
		return -WholePLN(-g)
	}
	return (g + 50) / 100 * 100
}

// Text writes an amount as "1 495.04", with ~ in front of a forecast and
// n/a for an unknown amount.
func Text(a Amount) string {
	if a.Status == Unknown {
		return "n/a"
	}

	g, sign := a.Grosze, ""
	if g < 0 {
		g, sign = -g, "-"
	}

	s := Decimal(g)
	for i := strings.IndexByte(s, '.') - 3; i > 0; i -= 3 {
		s = s[:i] + " " + s[i:]
	}

	if a.Status == Forecast {
		sign = "~" + sign
	}

	return sign + s
}

// OfficialText is Text of an official amount of g grosze.
func OfficialText(g int64) string { return Text(Amount{g, Official}) }

// ShortText is Text without the ".00" of a whole amount.
func ShortText(a Amount) string { return strings.TrimSuffix(Text(a), ".00") }

// Decimal writes grosze as "1234.56", the way a register or a CSV has it.
func Decimal(g int64) string {
	sign := ""
	if g < 0 {
		g, sign = -g, "-"
	}

	return fmt.Sprintf("%s%d.%02d", sign, g/100, g%100)
}

var amountArg = regexp.MustCompile(`^\d{1,9}([.,]\d{1,2})?$`)

// Parse reads an amount typed by a person, like 1758, 830.58 or 830,58, in
// grosze. Anything else, including 1e3, 1/3 or a negative amount, is not ok.
func Parse(s string) (int64, bool) {
	if !amountArg.MatchString(s) {
		return 0, false
	}
	r, _ := new(big.Rat).SetString(strings.Replace(s, ",", ".", 1))
	return RoundGrosze(r), true
}
