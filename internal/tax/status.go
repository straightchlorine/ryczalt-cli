package tax

import (
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// StatusRow is a month of the status table with where it stands today.
type StatusRow struct {
	Month Month    // the month
	Text  string   // where the month stands: what is due, late, paid
	Sev   Severity // how loud to say it
}

// YearSoFar is the revenue of the year's months shown, and the health bracket
// it is heading for.
type YearSoFar struct {
	Revenue money.Amount // the revenue of the months shown
	Bracket string       // the bracket's name, or n/a while some revenue is not known
}

// NextPayment is the month to pay for next, and what is owed for it.
type NextPayment struct {
	Month   Month        // the month to pay for
	Overdue bool         // its deadline has passed
	Owed    money.Amount // the ZUS still to pay
	Total   money.Amount // that and the ryczałt, when it is known and unpaid

	// RevenueToDate is the revenue from 1 January of Month's year to the end of
	// Month, without the suspended months: the figure of block XI, field 13 of
	// the ZUS DRA. It is nil when Month is of an earlier year than the view,
	// because only that year's open months are carried over.
	RevenueToDate *money.Amount
}

// PaidHint is the months whose deadline has passed with no payment recorded
// for any month of the year.
type PaidHint struct {
	From, To time.Time // the first and the last month
}

// YearToSettle is what is left to do for last year, while the window for it
// lasts: the PIT-28 and the annual health settlement.
type YearToSettle struct {
	Year   int     // the year left to settle
	Ends   YearEnd // the dates it is settled on
	PIT    bool    // the PIT-28 is not filed yet, as far as the dates go
	Health bool    // the health settlement is not due yet
}

// StatusView is what the status command shows of a year.
type StatusView struct {
	Year   int           // the year shown
	Today  time.Time     // the day it is shown for
	Rate   string        // the ryczałt rate, as written in the config
	Phase  string        // the ZUS phase of the last month shown
	Rules  money.Status  // how sure the year's figures are
	Rows   []StatusRow   // the months, last year's open ones first
	Next   int           // the row of the month to pay for next; -1 when nothing is open
	SoFar  *YearSoFar    // the year to date; nil without a month of the year
	Pay    *NextPayment  // the next payment; nil when nothing is open
	Hint   *PaidHint     // set when no payment is recorded for the year
	Settle *YearToSettle // set while last year still has to be settled
	Failed bool          // something is overdue, or an invoice is missing after its deadline
}

// StatusOf works out what status shows for year on day today. months are the
// months to show: last year's open ones first, then the year's own.
func StatusOf(c config.Config, year int, today time.Time, months []Month) StatusView {
	v := StatusView{
		Year:  year,
		Today: today,
		Rate:  c.Rate,
		Phase: phaseText(c, months, today),
		Rules: rules.Status(year),
		Next:  nextOpen(months),
	}

	for _, m := range months {
		text, sev := MonthState(m, today)
		v.Rows = append(v.Rows, StatusRow{m, text, sev})
		v.Failed = v.Failed || sev == SevFail
	}

	if len(months) == 0 {
		return v
	}

	v.SoFar = soFarOf(months, year)
	v.Hint = paidHintOf(months, year, today)
	v.Settle = settleOf(c, year, today)

	if v.Next >= 0 {
		v.Pay = nextPaymentOf(months[v.Next], today)
		v.Pay.RevenueToDate = revenueToDate(months, v.Next, year)
	}

	return v
}

// phaseText names the ZUS phase of the last month shown, which is today's
// month in the current year, or says the business is suspended.
func phaseText(c config.Config, months []Month, today time.Time) string {
	shown := today
	if len(months) > 0 {
		shown = months[len(months)-1].Start
	}

	text := zusPhase(c, shown).String() + " ZUS"
	if c.Chorobowa {
		text += " with chorobowa"
	}
	if c.Suspended(shown) {
		text = "suspended since " + c.SuspendedFrom.Format("2006-01")
	}

	return text
}

// nextOpen is the index of the first month with anything left to pay, or -1.
func nextOpen(months []Month) int {
	for i, m := range months {
		if m.ZUSOpen() || m.RyczOwed() {
			return i
		}
	}

	return -1
}

// soFarOf sums the revenue of year's months, not the ones carried over. It is
// nil without a month of the year.
func soFarOf(months []Month, year int) *YearSoFar {
	revenue := noAmount
	var latest *Month
	for i, m := range months {
		if m.Start.Year() != year {
			continue
		}

		revenue = revenue.Plus(m.Revenue)
		latest = &months[i]
	}

	if latest == nil {
		return nil
	}

	// the bracket follows the revenue: from the known part only it would be a guess
	bracket := rules.BracketName(latest.bracket)
	if revenue.Status == money.Unknown {
		bracket = "n/a"
	}

	return &YearSoFar{revenue, bracket}
}

// nextPaymentOf is what is owed for the month m on day today.
func nextPaymentOf(m Month, today time.Time) *NextPayment {
	p := &NextPayment{Month: m, Overdue: m.Due.Before(today), Owed: money.Amount{Grosze: m.zusOwed(), Status: m.ZUSDue().Status}}
	p.Total = p.Owed

	if !m.RyczPaid && m.Ryczalt.Status != money.Unknown {
		p.Total = p.Total.Plus(m.Ryczalt)
	}

	return p
}

// revenueToDate sums the revenue of year's months up to the one at index last,
// leaving out the suspended ones. A month whose invoice is not due yet makes
// the sum unknown, a missed one counts as 0. It is nil when that month is of
// an earlier year.
func revenueToDate(months []Month, last, year int) *money.Amount {
	if months[last].Start.Year() != year {
		return nil
	}

	sum := noAmount
	for _, m := range months[:last+1] {
		if m.Start.Year() != year || m.Suspended {
			continue
		}

		rev := m.Revenue
		if !m.Invoiced && !m.Missed {
			rev.Status = money.Unknown // the invoice is not out yet
		}

		sum = sum.Plus(rev)
	}

	return &sum
}

// paidHintOf is the months of year whose payment deadline has passed, when no
// payment is recorded for any of them. The months carried over are left out:
// they are the unpaid ones of a year that may well have payments, and status
// --year hints for that year. It is nil when there is nothing to hint at.
func paidHintOf(months []Month, year int, today time.Time) *PaidHint {
	anyPaid, first, last := false, -1, -1
	for i, m := range months {
		if m.Start.Year() != year {
			continue
		}

		anyPaid = anyPaid || m.ZUSPaid > 0 || m.RyczPaid

		if m.Suspended && !m.Invoiced {
			continue // nothing was due
		}

		if m.Due.Before(today) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}

	if anyPaid || last < 0 {
		return nil
	}

	return &PaidHint{months[first].Start, months[last].Start}
}

// settleOf is what is left to settle for the year before year: the PIT-28 and
// the health settlement. The tool has no record of the return being filed or
// the settlement paid, so each stays until its date passes. It is nil outside
// the window of the year's first months, when the business did not run last
// year, or when nothing is left.
func settleOf(c config.Config, year int, today time.Time) *YearToSettle {
	if !inCarryWindow(year, today) || !workedIn(c, year-1) {
		return nil
	}

	ends := YearEndDates(year - 1)
	s := &YearToSettle{Year: year - 1, Ends: ends, PIT: !today.After(ends.PITTo), Health: !today.After(ends.HealthBy)}

	if !s.PIT && !s.Health {
		return nil
	}

	return s
}
