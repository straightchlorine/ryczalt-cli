// Package rules holds the yearly figures the contributions are computed from,
// with where each came from and how sure it is, the contribution rates, the
// ryczałt rates and the health brackets.
// It knows no invoices, no payments and no configuration.
package rules

import (
	"fmt"
	"math/big"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// Status is the weakest status among the year's figures.
func Status(year int) money.Status {
	st := money.Official
	for _, k := range Keys {
		_, s := Lookup(year, k.Key)
		st = min(st, s)
	}
	return st
}

type rule struct {
	value  string // decimal PLN
	status money.Status
	source string
}

const zusRates2026 = "https://www.zus.pl/baza-wiedzy/skladki-wskazniki-odsetki/skladki/wysokosc-skladek-na-ubezpieczenia-spoleczne"

// rules are the yearly figures the contributions are computed from.
// A year's health_wage is added once GUS publishes it, and a forecast is
// replaced by the official figure. A missing year or key is unknown, never
// the value of an earlier year.
var rules = map[int]map[string]rule{
	2026: {
		"minimum_wage":  {"4806", money.Official, zusRates2026},
		"forecast_wage": {"9420", money.Official, zusRates2026},
		"health_wage":   {"9228.64", money.Official, "https://www.biznes.gov.pl/pl/portal/001052"},
	},
	2027: {
		"minimum_wage":  {"4950", money.Official, "Dz.U. 2026 poz. 1213"},
		"forecast_wage": {"10033", money.Official, "M.P. 2026 poz. 1098"},
	},
}

// Figure names one yearly figure of the table.
type Figure struct {
	Key   string // as in the table, e.g. "minimum_wage"
	Label string // what a person reads
}

// Keys are the figures in print order.
var Keys = []Figure{
	// minimalne wynagrodzenie; 30% of it is the preferential ZUS base
	{"minimum_wage", "minimum wage"},
	// prognozowane przeciętne wynagrodzenie; 60% of it is the full ZUS base
	{"forecast_wage", "forecast average wage"},
	// przeciętne wynagrodzenie w sektorze przedsiębiorstw w IV kwartale
	// poprzedniego roku, z wypłatami z zysku; the ryczałt health base
	{"health_wage", "average wage, Q4 of the year before"},
}

// staleRules lists the figures of the year of now that are not yet official.
// January is skipped, because the new figures usually appear by its end.
func staleRules(now time.Time) []string {
	if now.Month() == time.January {
		return nil
	}

	var out []string
	for _, k := range Keys {
		if _, st := Lookup(now.Year(), k.Key); st != money.Official {
			out = append(out, fmt.Sprintf("%d %s is %s", now.Year(), k.Key, st))
		}
	}

	return out
}

// Lookup is the value and status of one figure of a year; a missing year or
// key is unknown, with no value.
func Lookup(year int, key string) (*big.Rat, money.Status) {
	r, ok := rules[year][key]
	if !ok {
		return nil, money.Unknown
	}

	v, ok := new(big.Rat).SetString(r.value)
	if !ok {
		panic(fmt.Sprintf("rules %d %s: bad value %q", year, key, r.value))
	}

	return v, r.status
}

// Source is where a year's figure was published, "" for a figure that is not
// in the table.
func Source(year int, key string) string { return rules[year][key].source }
