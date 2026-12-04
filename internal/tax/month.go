// Package tax works out months and years from invoices and payments: what is
// due for each month and when, how a year settles, the views the status, year
// and forms commands show, and the findings about them. It does no I/O: the
// PLN value of an invoice comes in through a function value. It prints
// nothing.
package tax

import (
	"fmt"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// Month is one calendar month of business: ZUS is due for it whether or
// not it was invoiced, ryczałt only on what was invoiced.
type Month struct {
	Start     time.Time    // first day, UTC midnight
	Invoices  []string     // the numbers of the invoices whose revenue falls in the month
	Revenue   money.Amount // grosze; unknown when a rate could not be had
	Invoiced  bool         // some invoice falls in the month
	Ryczalt   money.Amount // whole PLN in grosze, before any deduction of ZUS; unknown while the month has no invoice
	Social    money.Amount // emerytalna, rentowa, wypadkowa, chorobowa
	FPFS      money.Amount // Fundusz Pracy and FS, due in the full ZUS phase
	Health    money.Amount // the health contribution
	bracket   int          // the health bracket, see rules.HealthBracket
	Due       time.Time    // the day the month's payments are due, the next working day when the 20th is a day off
	Suspended bool         // the business is suspended all month: no ZUS or health contribution is due
	Missed    bool         // no invoice and its deadline has passed: the month counts as one without revenue
	unrated   []string     // invoices whose NBP rate could not be had

	ZUSPaid    int64           // social, health and FP/FS recorded as paid, grosze
	ZUSPaidOn  time.Time       // the last day some part of the ZUS was paid
	RyczPaid   bool            // any ryczałt payment counts: paying less after deductions is lawful
	RyczPaidOn time.Time       // the day the ryczałt was paid
	zusKinds   map[string]bool // the ZUS kinds (social, health, fpfs) with a payment recorded
}

// noAmount is an official zero.
var noAmount = money.Amount{Grosze: 0, Status: money.Official}

// monthStart is the first day of t's month, at UTC midnight.
func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// ZUSDue is the month's social and health contributions and FP/FS together.
func (m Month) ZUSDue() money.Amount {
	return m.Social.Plus(m.FPFS).Plus(m.Health)
}

// zusOwed is what is left of the month's ZUS, in grosze. Check ZUSDue().Status
// first: with an unknown amount it counts only the known part.
func (m Month) zusOwed() int64 { return max(0, m.ZUSDue().Grosze-m.ZUSPaid) }

// RyczOwed says ryczałt is still to pay: a month whose ryczałt comes to
// nothing owes nothing, but an unknown amount may still be owed.
func (m Month) RyczOwed() bool {
	return m.Invoiced && !m.RyczPaid && (m.Ryczalt.Status == money.Unknown || m.Ryczalt.Grosze > 0)
}

// paymentDue is the day the month's ryczałt and ZUS are due: the 20th of the
// next month, or the next working day when that is a day off.
func paymentDue(start time.Time) time.Time {
	return calendar.NextMonthDeadline("PL", start, 20)
}

// ZUSOpen says some of the month's ZUS is still to pay. A part whose amount is
// unknown stays open until a payment of its kind is recorded.
func (m Month) ZUSOpen() bool {
	parts := []struct {
		kind   string
		amount money.Amount
	}{{"social", m.Social}, {"fpfs", m.FPFS}, {"health", m.Health}}

	for _, p := range parts {
		if p.amount.Status == money.Unknown && !m.zusKinds[p.kind] {
			return true
		}
	}

	return m.ZUSPaid < m.ZUSDue().Grosze
}

// zusPhase is the social contribution phase in month m.
func zusPhase(c config.Config, m time.Time) rules.Phase {
	switch {
	case !c.UlgaUntil.IsZero() && !m.After(c.UlgaUntil):
		return rules.PhaseUlga
	case !c.PreferentialUntil.IsZero() && !m.After(c.PreferentialUntil):
		return rules.PhasePreferential
	}

	return rules.PhaseFull
}

// BuildYear works out every month of year from the business start up to
// today's month, and returns notes on invoices left out or in suspended
// months. The rate in c must be one of rules.RyczaltRates, or it panics. today
// is a UTC-midnight date.
func BuildYear(
	c config.Config,
	invs []archive.Invoice,
	pays []payments.Payment,
	year int,
	today time.Time,
	pln PLNFunc,
) ([]Month, []string) {
	first := firstMonth(c, year)
	byMonth, notes := invoicesByMonth(c, invs, year)

	thisMonth := monthStart(today)
	toDate := yearToDate{
		revenue:     noAmount,
		basisPoints: rules.RateBasisPoints(c.Rate),
	}

	var months []Month
	for m := first; m.Year() == year && !m.After(thisMonth); m = m.AddDate(0, 1, 0) {
		row := Month{Start: m, Revenue: noAmount}
		row.Due = paymentDue(m)

		notes = append(notes, row.addInvoices(byMonth[m], pln)...)
		row.Missed = !row.Invoiced && !c.Suspended(m) && today.After(archive.InvoiceDeadline(m))

		notes = append(notes, toDate.contributions(c, &row, year)...)
		toDate.ryczalt(&row)
		row.recordPayments(pays)

		months = append(months, row)
	}

	return months, notes
}

// firstMonth is the first month of year the business ran in.
func firstMonth(c config.Config, year int) time.Time {
	first := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	if c.BusinessStart.After(first) {
		return c.BusinessStart
	}

	return first
}

// invoicesByMonth groups the invoices by the month their revenue falls in. The
// notes name the year's invoices that fall before the business started.
func invoicesByMonth(
	c config.Config,
	invs []archive.Invoice,
	year int,
) (map[time.Time][]archive.Invoice, []string) {
	var notes []string
	byMonth := map[time.Time][]archive.Invoice{}
	for _, inv := range invs {
		d := RevenueDate(c.RevenueBasis, inv)
		m := monthStart(d)
		byMonth[m] = append(byMonth[m], inv)

		if note := BeforeStartNote(c, inv.Number, d); d.Year() == year && note != "" {
			notes = append(notes, note)
		}
	}

	return byMonth, notes
}

// BeforeStartNote is the note on an invoice, numbered number, whose revenue
// date d falls in a month before the business started; "" when it does not.
func BeforeStartNote(c config.Config, number string, d time.Time) string {
	m := monthStart(d)
	if !m.Before(c.BusinessStart) {
		return ""
	}

	return fmt.Sprintf("%s: revenue on %s, before tax.business_start; not counted",
		number, d.Format(time.DateOnly))
}

// addInvoices adds the month's invoices and their revenue in PLN. An invoice
// whose rate could not be had makes the revenue unknown; the notes name it.
func (m *Month) addInvoices(invs []archive.Invoice, pln PLNFunc) (notes []string) {
	for _, inv := range invs {
		m.Invoices = append(m.Invoices, inv.Number)
		m.Invoiced = true

		g, _, err := pln(inv)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v", inv.Number, err))
			m.unrated = append(m.unrated, inv.Number)
			m.Revenue.Status = money.Unknown
			continue
		}

		m.Revenue.Grosze += g
	}

	return notes
}

// yearToDate is what the months of a year have added up to so far: ryczałt
// and the health bracket are worked out from 1 January, not month by month.
type yearToDate struct {
	revenue     money.Amount
	social      int64 // the social contributions of the months so far, grosze
	tax         int64 // the ryczałt of the months so far, whole PLN in grosze
	basisPoints int64 // the ryczałt rate in hundredths of a percent
}

// contributions sets the month's social, health and bracket, and zeroes the
// contributions in a suspended month. Its notes name the invoices of such a
// month.
func (t *yearToDate) contributions(c config.Config, row *Month, year int) (notes []string) {
	m := row.Start

	row.Social, row.FPFS = rules.SocialMonthly(year, zusPhase(c, m), rules.Sickness(c.Chorobowa))

	// the bracket follows revenue from 1 January less the social contributions;
	// NOTE: those are assumed paid on time until payments are recorded
	t.revenue = t.revenue.Plus(row.Revenue)
	if !c.Suspended(m) {
		t.social += row.Social.Grosze
	}
	row.bracket = rules.HealthBracket(t.revenue.Grosze - t.social)

	row.Health = rules.HealthMonthly(year, row.bracket)
	if t.revenue.Status == money.Unknown {
		row.Health.Status = money.Unknown
	}

	if !c.Suspended(m) {
		return nil
	}

	row.Suspended = true
	row.Social, row.FPFS, row.Health = noAmount, noAmount, noAmount

	if row.Invoiced {
		notes = append(notes, fmt.Sprintf("%s: revenue in a suspended month (%s)",
			strings.Join(row.Invoices, ", "), m.Format("2006-01")))
	}

	return notes
}

// ryczaltOf is the ryczałt on a revenue or base of grosze: the amount rounded
// to whole PLN, times the rate (in hundredths of a percent), and the exact tax
// rounded once to whole PLN (Ordynacja podatkowa art. 63 § 1). A negative
// amount rounds half away from zero.
func ryczaltOf(grosze, basisPoints int64) int64 {
	if grosze < 0 {
		return -ryczaltOf(-grosze, basisPoints)
	}

	base := money.WholePLN(grosze)

	return (base*basisPoints + 500_000) / 1_000_000 * 100
}

// ryczalt sets the month's ryczałt from the revenue since 1 January (art. 21
// ustawy o zryczałtowanym podatku): the tax on it, less the tax of the earlier
// months.
func (t *yearToDate) ryczalt(row *Month) {
	tax := ryczaltOf(t.revenue.Grosze, t.basisPoints)

	row.Ryczalt = money.Amount{Grosze: tax - t.tax, Status: t.revenue.Status}
	if !row.Invoiced {
		row.Ryczalt.Status = money.Unknown
	}

	t.tax = tax
}

// recordPayments sets what the payments say was paid for the month.
func (m *Month) recordPayments(pays []payments.Payment) {
	for _, k := range []string{"social", "health", "fpfs"} {
		g, on, ok := payments.PaidFor(pays, m.Start, k)
		if ok {
			if m.zusKinds == nil {
				m.zusKinds = map[string]bool{}
			}
			m.zusKinds[k] = true
		}

		m.ZUSPaid += g
		if on.After(m.ZUSPaidOn) {
			m.ZUSPaidOn = on
		}
	}

	_, m.RyczPaidOn, m.RyczPaid = payments.PaidFor(pays, m.Start, "ryczalt")
}

// inCarryWindow says the view of year also lists last year's open months:
// from 1 January until last year's health settlement is due.
func inCarryWindow(year int, today time.Time) bool {
	return year == today.Year() && !today.After(YearEndDates(year-1).HealthBy)
}

// CarriedOver is last year's months with something still open while the
// window lasts, and the notes from building them. It returns neither when no
// month is open.
func CarriedOver(
	c config.Config,
	invs []archive.Invoice,
	pays []payments.Payment,
	year int,
	today time.Time,
	pln PLNFunc,
) ([]Month, []string) {
	if !inCarryWindow(year, today) {
		return nil, nil
	}

	last, notes := BuildYear(c, invs, pays, year-1, today, pln)

	var open []Month
	for _, m := range last {
		if m.ZUSOpen() || m.RyczOwed() || (!m.Invoiced && !m.Suspended) {
			open = append(open, m)
		}
	}

	if len(open) == 0 {
		return nil, nil
	}

	return open, notes
}

// workedIn says the business ran, not suspended, in some month of year.
func workedIn(c config.Config, year int) bool {
	return len(insuredMonths(c, year)) > 0
}

// insured says the business ran in month m (its first day): the month is not
// before the business start and not suspended.
func insured(c config.Config, m time.Time) bool {
	return !m.Before(c.BusinessStart) && !c.Suspended(m)
}

// MonthRanges writes months as "Jan-Oct" or "Jan-Mar, May"; a month of
// another year than year carries it, as in "Dec 2025". ms must be first days
// of months in UTC, in ascending order.
func MonthRanges(ms []time.Time, year int) string {
	name := func(m time.Time) string {
		if m.Year() != year {
			return m.Format("Jan 2006")
		}
		return m.Format("Jan")
	}

	var parts []string
	for i := 0; i < len(ms); {
		j := i
		for j+1 < len(ms) && ms[j+1].Equal(ms[j].AddDate(0, 1, 0)) {
			j++
		}

		switch {
		case i == j:
			parts = append(parts, name(ms[i]))
		case ms[i].Year() != ms[j].Year(): // across a new year: both ends carry theirs
			parts = append(parts, ms[i].Format("Jan 2006")+"-"+ms[j].Format("Jan 2006"))
		default:
			parts = append(parts, name(ms[i])+"-"+name(ms[j]))
		}

		i = j + 1
	}

	if len(parts) == 0 {
		return "none"
	}

	return strings.Join(parts, ", ")
}
