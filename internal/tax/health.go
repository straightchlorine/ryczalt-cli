package tax

import (
	"fmt"
	"slices"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// BilledRun is a run of months billed the same health amount.
type BilledRun struct {
	Months string // e.g. "Jan-Apr"
	Each   int64  // grosze a month
}

// healthBilled groups the months by the health amount billed, such as Jan-Apr
// at one amount and May-Dec at another. Callers must not use it while a Health
// amount is unknown: it reads Grosze and ignores Status.
func healthBilled(months []Month, year int) []BilledRun {
	var out []BilledRun
	var run []time.Time
	var cur int64 = -1
	flush := func() {
		if len(run) > 0 {
			out = append(out, BilledRun{MonthRanges(run, year), cur})
		}
	}

	add := func(m time.Time, g int64) {
		if g != cur {
			flush()
			run, cur = nil, g
		}
		run = append(run, m)
	}

	for _, m := range months {
		if m.Start.Year() == year {
			add(m.Start, m.Health.Grosze)
		}
	}

	flush()
	return out
}

// HealthCliff warns when the year is heading to within a month's revenue
// of a health bracket line, either side: the bracket is set by the whole
// year's base, so one more or one less month moves every month of the year.
func HealthCliff(c config.Config, months []Month, pays []payments.Payment, year int, today time.Time) (finding.Finding, bool) {
	// only the current year is checked, and not while an invoice's revenue is unknown, as the year-end base would be a guess
	if year != today.Year() || slices.ContainsFunc(months, func(m Month) bool { return m.Revenue.Status == money.Unknown }) {
		return finding.Finding{}, false
	}

	ext, extPays, ok := fullYear(c, months, pays, year)
	if !ok {
		return finding.Finding{}, false
	}

	var monthRevenue int64
	for _, m := range months {
		if m.Start.Year() == year && m.Invoiced {
			monthRevenue = m.Revenue.Grosze
		}
	}

	base := SettleYear(c, ext, extPays, year, time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)).HealthBase
	pln := func(g int64) string {
		return money.ShortText(money.Amount{Grosze: money.WholePLN(g), Status: money.Official})
	}

	cliff := func(format string, args ...any) (finding.Finding, bool) {
		return finding.Finding{Level: finding.Warn, Group: "health", Text: fmt.Sprintf(format, args...)}, true
	}

	for i, line := range rules.HealthThresholds {
		name := [...]string{"60k", "300k"}[i]

		switch d := base - line; {
		case d <= 0 && -d < monthRevenue:
			return cliff("year-end base ~%s, %s below the %s line; "+
				"crossing it moves the whole year into the higher band", pln(base), pln(-d), name)
		case d > 0 && d < monthRevenue:
			return cliff("year-end base ~%s, only %s above the %s line; "+
				"the whole year falls in the higher band", pln(base), pln(d), name)
		}
	}

	return finding.Finding{}, false
}
