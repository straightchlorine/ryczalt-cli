package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// cmdForms shows what goes into PIT-28(28) and block XII of the ZUS DRA
// for April, field by field, from the year's figures. Field numbers:
// PIT-28(28) as in the MF form definition (crd.e-instytucja.pl, entry 14369),
// DRA block XII as in the Poradnik ZUS DRA of May 2026.
func cmdForms(args []string) error {
	b, year, today, months, err := yearCommand("forms", args)
	if err != nil {
		return err
	}

	s := tax.SettleYear(b.c, months, b.pays, year, today)
	if len(s.Unrated) > 0 {
		return fmt.Errorf("no NBP rate yet for %s, so the PIT-28 figures would leave their revenue out; "+
			"try again once NBP has published it (ryczalt year %d says why)", strings.Join(s.Unrated, ", "), year)
	}

	b.found = append(b.found, tax.SheetFindings(b.c, s, b.pays)...)

	w := newReport(os.Stdout)
	printForms(w, today, tax.ViewForms(b.c, s, months, tax.EstimateYear(b.c, s, months, b.pays)))

	if len(b.found) > 0 {
		w.println()
		printFindings(w, b.found, finding.Warn)
	}

	return w.flush()
}

// printForms writes the form fields.
func printForms(w *report, today time.Time, v tax.FormsView) {
	state := "the year is complete"
	switch {
	case v.NoBusiness != "":
		state = v.NoBusiness
	case v.Estimate != "":
		state = "year not over: an estimate*"
	case !v.Complete:
		state = "nothing invoiced yet"
	}

	w.println(paint(w, bold, fmt.Sprintf("ryczalt forms %d", v.Year)))
	w.println(paint(w, dim, fmt.Sprintf("%s | %s\n", shortDay(today), state)))

	printPIT28(w, v.Year, v.PIT)

	w.println()
	printDRA(w, v.Year, v.DRA)

	if v.Estimate != "" {
		w.println("\n" + paint(w, dim, "* "+v.Estimate+"; run it again once the year is invoiced"))
	}
}

// printPIT28 writes the fields of PIT-28 of year.
func printPIT28(w *report, year int, f tax.PIT28Form) {
	window := fmt.Sprintf("file %s to %s, e-Urzad Skarbowy", f.From.Format(time.DateOnly), f.To.Format(time.DateOnly))
	w.println(paint(w, bold, f.Name) + "  " + paint(w, dim, window))

	if f.OtherYear {
		w.println("  " + tag(w, yellow, "WARN") + fmt.Sprintf(
			" the field numbers are those of PIT-28(28), the form for tax year %d; check them against the form for %d", tax.FormYear, year))
	}

	if f.RateUnmapped {
		w.println("  " + tag(w, yellow, "WARN") + " field numbers are mapped for the 12% rate only; use the amounts with care")
	}

	for _, field := range f.Fields {
		printField(w, field)
	}

	w.println("  " + paint(w, dim, "P_100, P_104, P_107, P_114, P_125, P_177 and P_224-P_230 follow from these; the rest is 0"))
}

// printDRA writes the fields of block XII of the ZUS DRA for April of year.
func printDRA(w *report, year int, f tax.DRAForm) {
	w.println(paint(w, bold, "ZUS DRA for April, block XII") + "  " + paint(w, dim, "health settlement, by "+f.By.Format(time.DateOnly)))

	if !f.Insured {
		w.println("  no insured month in the year: no settlement")
		return
	}

	for _, field := range f.Head {
		printField(w, field)
	}

	if f.WageMissing {
		w.println("  " + tag(w, yellow, "WARN") + fmt.Sprintf(
			" no %d figure for the average wage (health_wage) in the rules: fields 23 to 29 show n/a", year))
	}

	for _, field := range f.Settlement {
		printField(w, field)
	}
}

// printField writes one field of a form on a line: number, label, value, note.
func printField(w *report, f tax.FormField) {
	line := "  " + paint(w, cyan, fmt.Sprintf("%-9s", f.No)) + fmt.Sprintf("%-34s", f.Label) + fmt.Sprintf("%14s", f.Value)

	w.println(withNote(w, line, f.Note))
}
