package tax

import (
	"fmt"
	"math/big"
	"slices"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// YearSheet is a tax year settled: the PIT-28 figures and the annual
// health contribution settlement. Amounts are in grosze.
type YearSheet struct {
	Year     int          // the tax year
	Months   int          // insured months of business in the year (suspended ones left out)
	Complete bool         // every month over and invoiced (or past its invoice deadline without one), through December or until the business is suspended
	Revenue  money.Amount // revenue whose date falls in the year; unknown when an invoice has no NBP rate
	Unrated  []string     // the invoices without a rate: their revenue is left out of revenue
	idle     []time.Time  // months counted as without revenue: no invoice by the deadline

	SocialPaid int64 // social contributions paid in the year (art. 11 ust. 1 ustawy o ryczałcie)
	HealthPaid int64 // health contributions paid in the year; half of it is deducted (ust. 1a)
	HealthHalf int64 // half of HealthPaid, rounded up and capped at the revenue: the health deduction
	deductions int64 // social paid and HealthHalf, capped at revenue: what is left over is lost
	Base       int64 // grosze, a whole number of PLN
	Tax        int64 // grosze, the ryczałt on Base, a whole number of PLN
	Advances   int64 // ryczałt paid for the year's months, December's included
	Result     int64 // tax - advances: > 0 to pay, < 0 refund

	HealthBase     int64        // revenue less social paid, picks the yearly bracket
	Bracket        int          // 0, 1, 2
	HealthYearBase money.Amount // months x the yearly bracket's monthly base (DRA XII field 23)
	HealthYear     money.Amount // 9% of HealthYearBase (field 24); not the sum of the monthly amounts
	HealthMonthly  int64        // what was due month by month
	HealthSettle   int64        // HealthYear - HealthMonthly: > 0 top-up, < 0 refund on request
}

// YearEnd holds the dates on which a tax year is settled, all in the year
// after it. A return filed earlier than PITFrom counts as filed on 15
// February (art. 21 ust. 2 pkt 2), so PITFrom is not moved off days off.
type YearEnd struct {
	PITFrom  time.Time // PIT-28 is filed between PITFrom and PITTo
	PITTo    time.Time // the last day of April, moved off days off
	HealthBy time.Time // 20 May, moved off days off: the annual health settlement
}

// YearEndDates are the dates on which taxYear is settled.
func YearEndDates(taxYear int) YearEnd {
	return YearEnd{
		PITFrom:  time.Date(taxYear+1, 2, 15, 0, 0, 0, 0, time.UTC),
		PITTo:    calendar.ShiftDeadline("PL", time.Date(taxYear+1, 4, 30, 0, 0, 0, 0, time.UTC)),
		HealthBy: calendar.ShiftDeadline("PL", time.Date(taxYear+1, 5, 20, 0, 0, 0, 0, time.UTC)),
	}
}

// SettledYear is the year the PIT-28 and the health settlement are for on
// day today: last year through May, this year from June.
func SettledYear(today time.Time) int {
	if today.Month() <= time.May {
		return today.Year() - 1
	}

	return today.Year()
}

// SettleYear works the year out from its months and the recorded payments.
// months are the year's months in order, as BuildYear gives them; the last one
// decides whether the year runs to December. today only decides whether the
// last month is over. year must have a health_wage in rules for HealthYear to
// be known.
func SettleYear(c config.Config, months []Month, pays []payments.Payment, year int, today time.Time) YearSheet {
	s := YearSheet{Year: year, Revenue: noAmount, Complete: true}
	rate := rules.RateBasisPoints(c.Rate)

	for _, m := range months {
		if m.Start.Year() != year {
			continue
		}

		s.Revenue = s.Revenue.Plus(m.Revenue)
		s.Unrated = append(s.Unrated, m.unrated...)

		if m.Suspended {
			continue // not insured: no health contribution, no invoice expected
		}

		s.Months++
		s.HealthMonthly += m.Health.Grosze

		if m.Missed {
			s.idle = append(s.idle, m.Start)
		}
		if !m.Invoiced && !m.Missed || today.Before(m.Start.AddDate(0, 1, 0)) {
			s.Complete = false
		}
	}

	if len(months) == 0 || months[len(months)-1].Start.Month() != time.December &&
		!c.Suspended(months[len(months)-1].Start.AddDate(0, 1, 0)) {
		s.Complete = false
	}

	for _, p := range pays {
		if p.PaidOn.Year() == year {
			switch p.Kind {
			case "social":
				s.SocialPaid += p.Grosze
			case "health":
				s.HealthPaid += p.Grosze
			}
		}

		if p.Period.Year() == year && p.Kind == "ryczalt" {
			s.Advances += p.Grosze
		}
	}

	s.HealthHalf = min((s.HealthPaid+1)/2, max(s.Revenue.Grosze, 0))
	s.deductions = min(s.SocialPaid+s.HealthHalf, max(s.Revenue.Grosze, 0))
	s.Base = money.WholePLN(s.Revenue.Grosze - s.deductions)
	s.Tax = ryczaltOf(s.Base, rate)
	s.Result = s.Tax - s.Advances

	s.HealthBase = s.Revenue.Grosze - s.SocialPaid
	s.Bracket = rules.HealthBracket(s.HealthBase)

	// ZUS takes 9% of the year's base, so this can differ from the sum of the
	// monthly amounts by a few grosze (Poradnik ZUS DRA, block XII, example 14)
	b := rules.HealthBase(year, s.Bracket)
	s.HealthYearBase = money.Amount{Grosze: int64(s.Months) * b.Grosze, Status: b.Status}
	s.HealthYear = money.Amount{
		Grosze: money.RoundGrosze(new(big.Rat).Mul(money.Rat(s.HealthYearBase.Grosze), rules.RateHealth)),
		Status: b.Status,
	}
	s.HealthSettle = s.HealthYear.Grosze - s.HealthMonthly

	return s
}

// fullYear extends the year to December to estimate how it will end. A month
// still to come or to invoice is assumed to bring what the last invoiced one
// did, and a social, health or ryczałt payment not recorded is assumed paid on
// its deadline. months are the year's months in order, as BuildYear gives
// them. The health bracket of each assumed month follows the running revenue.
// It reports false when no month of the year was invoiced.
func fullYear(c config.Config, months []Month, pays []payments.Payment, year int) ([]Month, []payments.Payment, bool) {
	last, ok := lastInvoiced(months, year)
	if !ok {
		return nil, nil, false
	}

	ext := slices.Clone(months)
	for m := months[len(months)-1].Start.AddDate(0, 1, 0); m.Year() == year; m = m.AddDate(0, 1, 0) {
		next := Month{Start: m, Due: paymentDue(m)}
		if c.Suspended(m) {
			next.Suspended = true
			next.Social, next.FPFS, next.Health = noAmount, noAmount, noAmount
			ext = append(ext, next)
			continue
		}

		next.Social, next.FPFS = rules.SocialMonthly(year, zusPhase(c, m), rules.Sickness(c.Chorobowa))

		ext = append(ext, next)
	}

	// the months are worked out in order, each from the revenue since 1 January,
	// as BuildYear does for the real ones
	var revenue, taxSoFar, social int64
	basisPoints := rules.RateBasisPoints(c.Rate)

	extPays := slices.Clone(pays)
	for i := range ext {
		m := &ext[i]

		assumed := !m.Suspended && !m.Invoiced && !m.Missed
		if assumed {
			m.Invoiced, m.Revenue = true, last.Revenue
		}

		revenue += m.Revenue.Grosze
		if !m.Suspended {
			social += m.Social.Grosze
		}

		if assumed {
			m.bracket = rules.HealthBracket(revenue - social)
			m.Health = rules.HealthMonthly(year, m.bracket)
		}

		owed := ryczaltOf(revenue, basisPoints)
		if assumed {
			m.Ryczalt = money.Amount{Grosze: owed - taxSoFar, Status: money.Official}
		}

		taxSoFar = owed

		if m.Suspended {
			continue // nothing earned, nothing due
		}

		pay := func(kind string, g int64) {
			if _, _, ok := payments.PaidFor(pays, m.Start, kind); !ok && g > 0 {
				extPays = append(extPays, payments.Payment{PaidOn: m.Due, Period: m.Start, Kind: kind, Grosze: g})
			}
		}

		pay("social", m.Social.Grosze)
		pay("health", m.Health.Grosze)
		pay("ryczalt", m.Ryczalt.Grosze)
	}

	return ext, extPays, true
}

// lastInvoiced is the last month of year with an invoice; false when none.
func lastInvoiced(months []Month, year int) (Month, bool) {
	var last Month
	var found bool

	for _, m := range months {
		if m.Start.Year() == year && m.Invoiced {
			last, found = m, true
		}
	}

	return last, found
}

// assumedMonths are the months fullYear fills in, and the month they are
// assumed to be like. A month past its invoice deadline without an invoice is
// not one: it counts as without revenue.
func assumedMonths(c config.Config, months []Month, year int) (assumed []time.Time, like string) {
	if last, ok := lastInvoiced(months, year); ok {
		like = last.Start.Format("Jan")
	}

	for m := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC); m.Year() == year; m = m.AddDate(0, 1, 0) {
		if !insured(c, m) {
			continue
		}

		if i := slices.IndexFunc(months, func(x Month) bool { return x.Start.Equal(m) }); i < 0 || !months[i].Invoiced && !months[i].Missed {
			assumed = append(assumed, m)
		}
	}

	return assumed, like
}

// YearEstimate is how a year that is not over is expected to end: its months
// filled in to December, and settled on 31 December.
type YearEstimate struct {
	Months  []Month     // the year's months, filled in to December
	Sheet   YearSheet   // the year settled on 31 December
	Assumed []time.Time // the months filled in
	Like    string      // the month they are assumed to be like
}

// Assumption says which months the estimate fills in and like which, for the
// footnote of a figure it gives; year is the tax year.
func (e YearEstimate) Assumption(year int) string {
	if len(e.Assumed) == 0 {
		return "no month assumed, the year is not over yet"
	}

	return fmt.Sprintf("%s assumed like %s", MonthRanges(e.Assumed, year), e.Like)
}

// EstimateYear is the estimate of the year s settles, or nil when the year is
// complete, an invoice has no NBP rate, or no month was invoiced to go by.
func EstimateYear(c config.Config, s YearSheet, months []Month, pays []payments.Payment) *YearEstimate {
	if s.Complete || s.Revenue.Status == money.Unknown {
		return nil
	}

	ext, extPays, ok := fullYear(c, months, pays, s.Year)
	if !ok {
		return nil
	}

	assumed, like := assumedMonths(c, months, s.Year)
	end := time.Date(s.Year, 12, 31, 0, 0, 0, 0, time.UTC)

	return &YearEstimate{
		Months:  ext,
		Sheet:   SettleYear(c, ext, extPays, s.Year, end),
		Assumed: assumed,
		Like:    like,
	}
}
