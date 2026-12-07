package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// cmdStatus shows the months of the year with what is paid and what is due next.
func cmdStatus(args []string) error {
	fs, cfgFlag := commandFlags("status")
	todayOf := todayFlag(fs, "pretend today is `DATE` (YYYY-MM-DD)", "2026-11-20")
	yearFlag := fs.String("year", "", "show `YEAR` instead of this one")
	if err := parseFlags(fs, args); err != nil {
		return usagef("%w", err)
	}

	if fs.NArg() > 0 {
		return usagef("status takes no arguments, got %q", fs.Args())
	}

	today, err := todayOf()
	if err != nil {
		return err
	}

	year := today.Year()
	if flagSet(fs, "year") {
		var ok bool
		if year, ok = parseYear([]string{*yearFlag}); !ok {
			return usagef("--year wants a year like 2026, got %q", *yearFlag)
		}
	}

	b, err := openBooks(*cfgFlag)
	if err != nil {
		return err
	}

	if err := b.readAll(); err != nil {
		return err
	}

	v, found := b.status(year, today)

	w := newReport(os.Stdout)
	printStatus(w, v, found)
	if err := w.flush(); err != nil {
		return err
	}

	if v.Failed {
		return errFailed
	}

	return nil
}

// stateTags gives the tag word and colour that the status table puts before a state of
// each severity.
var stateTags = map[tax.Severity]struct{ name, colour string }{
	tax.SevFail: {"FAIL", red},
	tax.SevWarn: {"WARN", yellow},
	tax.SevInfo: {"INFO", cyan},
	tax.SevOK:   {"OK", green},
}

// printStatus writes the report.
func printStatus(w *report, v tax.StatusView, found []finding.Finding) {
	w.println(paint(w, bold, fmt.Sprintf("ryczalt %d", v.Year)))
	w.println(paint(w, dim, fmt.Sprintf(
		"%s | %s%% ryczalt | %s | rules %s\n",
		shortDay(v.Today),
		v.Rate,
		v.Phase,
		v.Rules,
	)))

	if len(v.Rows) == 0 {
		w.printf("No months of business in %d up to today.\n", v.Year)
		printStatusFindings(w, found)

		return
	}

	printStatusTable(w, v)
	printYearSoFar(w, v)
	printNextPayment(w, v)
	printStatusReminders(w, v)
	printStatusFindings(w, found)
}

// statusLabel is the dim label that heads a line of the blocks under the table.
func statusLabel(w *report, s string) string { return paint(w, dim, fmt.Sprintf("%-13s", s)) }

// printStatusTable writes the table of months, and the note on its Ryczalt column.
func printStatusTable(w *report, v tax.StatusView) {
	const colState = 7
	rows := [][]string{
		{"Month", "Invoice", "Revenue PLN", "Ryczalt*", "Social", "Health", "Due", "State"},
	}

	levels := []tax.Severity{tax.SevNone}
	for _, r := range v.Rows {
		m := r.Month

		inv := "-"
		if len(m.Invoices) > 0 {
			inv = m.Invoices[0]
			if len(m.Invoices) > 1 {
				inv += fmt.Sprintf(" +%d", len(m.Invoices)-1)
			}
		}

		revenue := money.Text(m.Revenue)
		if !m.Invoiced {
			revenue = "-"
		}

		text := r.Text
		if r.Sev != tax.SevNone {
			t := stateTags[r.Sev]
			text = strings.TrimSpace(tag(w, t.colour, t.name) + " " + text)
		}

		rows = append(rows, []string{
			m.Start.Format("2006-01"), inv, revenue, money.ShortText(m.Ryczalt), money.Text(m.Social.Plus(m.FPFS)),
			money.Text(m.Health), shortDay(m.Due), text,
		})
		levels = append(levels, r.Sev)
	}

	right := []bool{false, false, true, true, true, true, false, false}
	printTable(w, rows, right, func(r, col int) string {
		cell := rows[r][col]
		switch {
		case r == 0:
			return bold
		case col == colState && levels[r] != tax.SevNone:
			return "" // the tag carries its own colour
		case levels[r] == tax.SevOK: // a settled month is dimmed
			return dim
		case cell == "n/a" || cell == "-":
			return dim
		case strings.HasPrefix(cell, "~"):
			return yellow
		case r-1 == v.Next && (col == 3 || col == 4 || col == 5 || col == 6):
			return bold
		}

		return ""
	})

	w.println("\n" + paint(
		w,
		dim,
		"* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions",
	),
	)
}

// printYearSoFar writes the revenue of the year's months shown, and the
// health bracket it is heading for.
func printYearSoFar(w *report, v tax.StatusView) {
	if v.SoFar == nil {
		return
	}

	w.printf("\n%s %s PLN revenue, health bracket %s\n", statusLabel(w, "Year so far"),
		paint(w, bold, money.Text(v.SoFar.Revenue)), v.SoFar.Bracket)
}

// printNextPayment writes what is owed for the next month to pay for.
func printNextPayment(w *report, v tax.StatusView) {
	if v.Pay == nil {
		return
	}

	m := v.Pay.Month

	row := func(name, value, note string, loud bool) { printRow(w, 11, name, value, note, loud) }

	head := statusLabel(w, "Next payment")
	if v.Pay.Overdue {
		head = paint(w, red, fmt.Sprintf("%-13s", "Overdue"))
	}

	w.printf("\n%s %s, for %s\n", head,
		paint(w, bold, shortDay(m.Due)), m.Start.Format("2006-01"))

	switch {
	case !m.ZUSOpen():
		// no ZUS is open: show a row only when some was paid
		if m.ZUSPaid > 0 {
			row("zus", "", "paid "+m.ZUSPaidOn.Format(time.DateOnly), false)
		}
	case m.ZUSPaid == 0:
		note := fmt.Sprintf("social %s, health %s", money.Text(m.Social), money.Text(m.Health))
		if m.FPFS.Status == money.Unknown || m.FPFS.Grosze != 0 {
			note += ", FP/FS " + money.Text(m.FPFS)
		}
		row("zus", money.Text(v.Pay.Owed), note, false)
	default:
		row("zus", money.Text(v.Pay.Owed), "left of "+money.Text(m.ZUSDue()), false)
	}

	switch {
	case m.RyczPaid:
		row("ryczalt", "", "paid "+m.RyczPaidOn.Format(time.DateOnly), false)
	case m.Ryczalt.Status != money.Unknown:
		row("ryczalt", money.Text(m.Ryczalt), "in full*", false)
	default:
		row("ryczalt", "", "not yet invoiced", false)
	}

	row("total", money.Text(v.Pay.Total), "PLN", true)

	if v.Pay.RevenueToDate != nil {
		months := "Jan"
		if m.Start.Month() > time.January {
			months += "-" + m.Start.Format("Jan")
		}

		row("revenue", money.Text(*v.Pay.RevenueToDate), months+", for the ZUS DRA (block XI, field 13)", false)
	}
}

// printStatusReminders writes the hint to record payments, and what is still
// to settle for last year.
func printStatusReminders(w *report, v tax.StatusView) {
	if h := v.Hint; h != nil {
		rng := h.From.Format("2006-01")
		if h.To.After(h.From) {
			rng += ".." + h.To.Format("2006-01")
		}

		w.printf("\n%s no payments recorded yet; if all were paid on time: ryczalt paid --on-due %s\n",
			tag(w, cyan, "INFO"),
			rng,
		)
	}

	if s := v.Settle; s != nil {
		var todo []string
		if s.PIT {
			todo = append(todo, "PIT-28 between "+s.Ends.PITFrom.Format(time.DateOnly)+" and "+s.Ends.PITTo.Format(time.DateOnly))
		}
		if s.Health {
			todo = append(todo, "health settlement by "+s.Ends.HealthBy.Format(time.DateOnly)+" (ryczalt year)")
		}

		w.printf("\n%s %d still to settle: %s\n", tag(w, cyan, "INFO"), s.Year, strings.Join(todo, ", "))
	}
}

// printStatusFindings writes the warnings about the archive, and how many
// other notes ryczalt check has.
func printStatusFindings(w *report, found []finding.Finding) {
	more := 0
	for _, f := range found {
		if f.Level != finding.Warn {
			more++
		}
	}

	if more < len(found) {
		w.println()
		printFindings(w, found, finding.Warn)
	}

	if more > 0 {
		notes := "notes"
		if more == 1 {
			notes = "note"
		}

		w.printf("\n%s\n",
			paint(w, dim, fmt.Sprintf("%d more %s about the archive: ryczalt check", more, notes)),
		)
	}
}
