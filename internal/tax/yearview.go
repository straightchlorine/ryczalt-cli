package tax

import (
	"fmt"
	"slices"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
)

// YearView is what the year command shows of a year's figures.
type YearView struct {
	Today    time.Time     // the day the view is for
	Rate     string        // the ryczałt rate, as written in the config
	Sheet    YearSheet     // the year as it stands
	State    string        // one line on where the year stands
	Ends     YearEnd       // the dates the year is settled on
	Estimate *YearEstimate // how the year is expected to end; nil when the year is complete or cannot be told
	Settle   YearSheet     // the sheet the health settlement is on: the estimate's, else Sheet
	Billed   []BilledRun   // the health amounts billed, month by month; none while a revenue is unknown

	Insured  []time.Time // the months of the year the business ran, not suspended
	Invoiced []time.Time // of the months shown, those invoiced
	RyczPaid []time.Time // those with their ryczałt paid
	ZUSPaid  []time.Time // those with their ZUS paid
	Next     *Month      // the first month with something left to do

	ZUSIn      []time.Time // the months whose ZUS was paid during the year, of whatever year
	ZUSEarlier []time.Time // of those, the months of earlier years: December's, paid in January
}

// NoRevenue says an invoice has no NBP rate yet, so the figures that depend
// on the revenue are not known.
func (v YearView) NoRevenue() bool { return v.Sheet.Revenue.Status == money.Unknown }

// ViewYear is the view of the year s settles, on day today. A year that is
// not over is estimated to its end.
func ViewYear(c config.Config, s YearSheet, months []Month, pays []payments.Payment, today time.Time) YearView {
	v := YearView{
		Today:  today,
		Rate:   c.Rate,
		Sheet:  s,
		State:  yearState(c, s, today),
		Ends:   YearEndDates(s.Year),
		Settle: s,
	}

	if v.Estimate = EstimateYear(c, s, months, pays); v.Estimate != nil {
		v.Settle = v.Estimate.Sheet
	}

	if !v.NoRevenue() {
		billed := months
		if v.Estimate != nil {
			billed = v.Estimate.Months
		}

		v.Billed = healthBilled(billed, s.Year)
	}

	v.Insured = insuredMonths(c, s.Year)
	v.Invoiced, v.RyczPaid, v.ZUSPaid = settledMonths(months, s.Year)
	v.Next = nextToDo(months, s.Year)
	v.ZUSIn, v.ZUSEarlier = zusPaidIn(pays, s.Year)

	return v
}

// noBusinessText says a year lies before the business started.
func noBusinessText(c config.Config, year int) string {
	return fmt.Sprintf("no business in %d: it started %s", year, c.BusinessStart.Format("2006-01"))
}

// yearState is one line on where the year stands: suspended, before the
// business, not over, or complete.
func yearState(c config.Config, s YearSheet, today time.Time) string {
	thisMonth := monthStart(today)
	switch {
	case c.Suspended(thisMonth) && thisMonth.Year() == s.Year:
		return "business suspended since " + c.SuspendedFrom.Format("2006-01")
	case c.BusinessStart.Year() > s.Year:
		return noBusinessText(c, s.Year)
	case !s.Complete:
		return "year not over: figures so far, and a year-end estimate"
	}

	return "the year is complete"
}

// insuredMonths are the months of year in which the business ran: from its
// start, and not suspended.
func insuredMonths(c config.Config, year int) []time.Time {
	var out []time.Time
	for m := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC); m.Year() == year; m = m.AddDate(0, 1, 0) {
		if insured(c, m) {
			out = append(out, m)
		}
	}

	return out
}

// settledMonths are the months of year that were invoiced, that have their
// ryczałt paid, and that have their ZUS paid in full.
func settledMonths(months []Month, year int) (invoiced, ryczPaid, zusPaid []time.Time) {
	for _, m := range months {
		if m.Start.Year() != year {
			continue
		}

		if m.Invoiced {
			invoiced = append(invoiced, m.Start)
		}
		if m.RyczPaid {
			ryczPaid = append(ryczPaid, m.Start)
		}
		if m.ZUSPaid > 0 && !m.ZUSOpen() {
			zusPaid = append(zusPaid, m.Start)
		}
	}

	return invoiced, ryczPaid, zusPaid
}

// nextToDo is the first month of year with something left to do: ZUS or
// ryczałt to pay, or an invoice to issue. A month past its invoice deadline
// without an invoice is one without revenue, not one to do.
func nextToDo(months []Month, year int) *Month {
	for i, m := range months {
		if m.Start.Year() == year && !m.Suspended && (m.ZUSOpen() || m.RyczOwed() || !m.Invoiced && !m.Missed) {
			return &months[i]
		}
	}

	return nil
}

// zusPaidIn are the months whose social or health contribution was paid
// during year, whatever month it was for: what is deducted. earlier are those
// of other years.
func zusPaidIn(pays []payments.Payment, year int) (in, earlier []time.Time) {
	for _, p := range pays {
		if p.PaidOn.Year() == year && (p.Kind == "social" || p.Kind == "health") && !slices.Contains(in, p.Period) {
			in = append(in, p.Period)
		}
	}
	slices.SortFunc(in, func(a, b time.Time) int { return a.Compare(b) })

	earlier = slices.DeleteFunc(slices.Clone(in), func(m time.Time) bool { return m.Year() == year })

	return in, earlier
}
