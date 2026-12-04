package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// cmdYear shows how a year stands for PIT-28 and the health settlement: the figures, and what is still to do.
func cmdYear(args []string) error {
	b, year, today, months, err := yearCommand("year", args)
	if err != nil {
		return err
	}

	if f, ok := tax.HealthCliff(b.c, months, b.pays, year, today); ok {
		b.found = append(b.found, f)
	}

	s := tax.SettleYear(b.c, months, b.pays, year, today)
	b.found = append(b.found, tax.SheetFindings(b.c, s, b.pays)...)

	w := newReport(os.Stdout)
	printYear(w, tax.ViewYear(b.c, s, months, b.pays, today))

	if len(b.found) > 0 {
		w.println()
		printFindings(w, b.found, finding.Warn)
	}

	return w.flush()
}

// yearRow writes one figure of the year view on a line: label, value, note.
func yearRow(w *report, label, value, note string, loud bool) {
	printRow(w, 26, label, value, note, loud)
}

// yearText writes a label and a text on a line.
func yearText(w *report, label, value string) {
	w.println("  " + paint(w, cyan, fmt.Sprintf("%-26s", label)) + value)
}

// yearHead writes a heading, with a note after it.
func yearHead(w *report, title, note string) {
	if note != "" {
		note = "  " + paint(w, dim, note)
	}

	w.println(paint(w, bold, title) + note)
}

// printYear writes the year-end view: progress, the PIT-28 sheet and the health settlement.
func printYear(w *report, v tax.YearView) {
	s := v.Sheet

	w.println(paint(w, bold, fmt.Sprintf("ryczalt year %d", s.Year)))
	w.println(paint(w, dim, fmt.Sprintf("%s | %s%% ryczalt | %s\n", shortDay(v.Today), v.Rate, v.State)))

	printYearProgress(w, v)

	w.println()
	printPIT28Sheet(w, v)

	w.println()
	printHealthSettlement(w, v)

	if v.Estimate != nil {
		w.println("\n" + paint(w, dim, "* "+v.Estimate.Assumption(s.Year)+"; final once the year is invoiced"))
	}
}

// printYearProgress writes how far the year has got: what is invoiced and
// paid, and what comes next.
func printYearProgress(w *report, v tax.YearView) {
	s := v.Sheet

	count := func(ms []time.Time) string {
		return fmt.Sprintf("%-12s %2d of %d months", tax.MonthRanges(ms, s.Year), len(ms), len(v.Insured))
	}

	yearHead(w, fmt.Sprintf("Where %d stands", s.Year), "")
	yearText(w, "invoiced", count(v.Invoiced))
	yearText(w, "ryczalt paid", count(v.RyczPaid))

	zus := count(v.ZUSPaid)
	if len(v.ZUSEarlier) > 0 {
		zus += " + " + tax.MonthRanges(v.ZUSEarlier, s.Year)
	}
	yearText(w, "ZUS paid", zus)

	if m := v.Next; m != nil {
		next := "ZUS by " + shortDay(m.Due)
		switch {
		case m.RyczOwed():
			next += ", ryczalt by " + shortDay(m.Due)
		case !m.Invoiced && !m.Missed:
			next += ", ryczalt once invoiced"
		}

		if !m.ZUSOpen() {
			next = strings.Replace(next, "ZUS by "+shortDay(m.Due)+", ", "", 1)
		}

		yearText(w, "next", fmt.Sprintf("%-12s %s", m.Start.Format("Jan"), next))
	}
}

// yearResult labels result as to pay (which includes zero), as a refund when it is negative,
// or as n/a while the revenue is not known. prefix goes in front of the label.
func yearResult(v tax.YearView, prefix string, result int64) (label, value string) {
	switch {
	case v.NoRevenue():
		return prefix + "to pay or refund", "n/a"
	case result >= 0:
		return prefix + "to pay", money.OfficialText(result)
	}

	return prefix + "refund", money.OfficialText(-result)
}

// deduction shows an amount as taken off, with a minus sign unless it is zero.
func deduction(g int64) string {
	if g == 0 {
		return money.OfficialText(0)
	}

	return "-" + money.OfficialText(g)
}

// printPIT28Sheet writes the figures of the PIT-28 settlement, and the
// estimate of how it ends while the year runs.
func printPIT28Sheet(w *report, v tax.YearView) {
	s := v.Sheet
	pln := money.OfficialText

	dep := func(text string) string { // a figure that depends on the revenue
		if v.NoRevenue() {
			return "n/a"
		}
		return text
	}

	yearHead(w, fmt.Sprintf("PIT-28 for %d", s.Year),
		"filed "+v.Ends.PITFrom.Format(time.DateOnly)+" to "+v.Ends.PITTo.Format(time.DateOnly))
	yearRow(w, "revenue", money.Text(s.Revenue), "invoiced "+tax.MonthRanges(v.Invoiced, s.Year), false)

	yearRow(w, "- social ZUS paid", deduction(s.SocialPaid),
		"for "+tax.MonthRanges(v.ZUSIn, s.Year)+", paid in "+strconv.Itoa(s.Year), false)

	half := deduction(s.HealthHalf)
	if v.NoRevenue() {
		half = "n/a" // the half is capped at the revenue
	}

	yearRow(w, "- 50% of health ZUS paid", half, "half of "+pln(s.HealthPaid)+": ryczalt deducts half", false)

	yearRow(w, "= taxable base", dep(pln(s.Base)), "rounded to whole PLN", false)
	yearRow(w, "ryczalt "+v.Rate+"%", dep(pln(s.Tax)), "", false)
	yearRow(w, "- ryczalt already paid", deduction(s.Advances), tax.MonthRanges(v.RyczPaid, s.Year)+", in full", false)

	label, value := yearResult(v, "= ", s.Result)
	if !s.Complete {
		label += " so far"
	}
	yearRow(w, label, value, "", true)

	if v.Estimate != nil {
		l, val := yearResult(v, "", v.Settle.Result)
		yearRow(w, "year-end estimate", "~"+val, l+" if the rest goes like "+v.Estimate.Like, true)
	}
}

// printHealthSettlement writes the annual health settlement: what is due for the year,
// what the months billed, and the difference.
func printHealthSettlement(w *report, v tax.YearView) {
	s, h := v.Sheet, v.Settle
	estimated := v.Estimate != nil
	pln := money.OfficialText

	// ~ marks a figure from the year-end estimate
	est := func(text string) string {
		if estimated {
			return "~" + text
		}
		return text
	}

	due := v.Ends.HealthBy
	dueNote := "due " + due.Format(time.DateOnly) + " with the ZUS DRA for April"
	if estimated {
		w.println(paint(w, bold, fmt.Sprintf("Estimated health settlement for %d", s.Year)) + "  " +
			paint(w, dim, dueNote) + paint(w, bold+";"+yellow, "*"))
	} else {
		yearHead(w, fmt.Sprintf("Health settlement for %d", s.Year), dueNote)
	}

	yearRow(w, "revenue", est(money.Text(h.Revenue)), "", false)
	yearRow(w, "- social ZUS paid", est(deduction(h.SocialPaid)), "paid in "+strconv.Itoa(s.Year), false)

	if v.NoRevenue() {
		yearRow(w, "= yearly base", "n/a", "the bracket needs the revenue", false)
		yearRow(w, "due for the year", "n/a", "", false)
	} else {
		yearRow(w, "= yearly base", est(pln(money.WholePLN(h.HealthBase))), "sets the bracket: "+rules.BracketName(h.Bracket), false)
		yearRow(w, "due for the year", money.Text(h.HealthYear),
			fmt.Sprintf("9%% of %d x %s", h.Months, money.Text(rules.HealthBase(s.Year, h.Bracket))), false)
	}

	var parts, below []string
	for _, b := range v.Billed {
		parts = append(parts, b.Months+" "+pln(b.Each))
		if d := rules.HealthMonthly(s.Year, h.Bracket).Grosze - b.Each; d > 0 {
			below = append(below, fmt.Sprintf("%s billed at %s instead of %s", b.Months,
				pln(b.Each), money.Text(rules.HealthMonthly(s.Year, h.Bracket))))
		}
	}

	billedValue, billedNote := "n/a", strings.Join(parts, ", ")
	if !v.NoRevenue() {
		billedValue = deduction(h.HealthMonthly)
	}
	if h.HealthYear.Status == money.Unknown {
		billedValue, billedNote = "n/a", "" // no wage figure for the year: the amounts billed are not known
	}

	yearRow(w, "- billed month by month", billedValue, billedNote, false)

	switch {
	case v.NoRevenue():
		yearRow(w, "= difference", "n/a", "no NBP rate for some invoice", true)
	case h.Months == 0:
		yearRow(w, "= difference", pln(0), "no insured month in the year: no settlement", true)
	case h.HealthYear.Status == money.Unknown:
		yearRow(w, "= difference", "n/a", "no health figures for the year yet", true)
	case h.HealthSettle > 0:
		yearRow(w, "= to pay by "+due.Format("2 Jan"), est(pln(h.HealthSettle)), strings.Join(below, ", "), true)
	case h.HealthSettle < 0:
		yearRow(w, "= overpaid", est(pln(-h.HealthSettle)), "refund on request", true)
	default:
		yearRow(w, "= difference", pln(0), "", true)
	}
}
