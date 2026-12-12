package main

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/register"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// ewidArgs are what the command line of ewid asks for.
type ewidArgs struct {
	cfg        string
	year       int
	csv, jpk   bool
	correction bool // with jpk: a correction of a file already sent
}

// parseEwidArgs reads the command line of ewid.
func parseEwidArgs(args []string) (ewidArgs, error) {
	flags, cfgFlag := commandFlags("ewid")
	asCSV := flags.Bool("csv", false, "write the register as CSV")
	asJPK := flags.Bool("jpk", false, "write the register as a JPK_EWP(4) file")
	correction := flags.Bool(
		"correction",
		false,
		"with --jpk: a correction (CelZlozenia 2) of a file already sent",
	)

	if err := parseFlags(flags, args); err != nil {
		return ewidArgs{}, usagef("%w", err)
	}

	// last year through May, this year after
	year := tax.SettledYear(todayWarsaw())

	switch y, ok := parseYear(flags.Args()); {
	case ok:
		year = y
	case flags.NArg() > 0:
		return ewidArgs{}, usageErr("ewid", "ewid takes at most one YEAR, like 2026, got %q", flags.Args())
	}

	switch {
	case *asCSV && *asJPK:
		return ewidArgs{}, usageErr("ewid", "--csv and --jpk exclude each other")
	case *correction && !*asJPK:
		return ewidArgs{}, usageErr("ewid", "--correction goes with --jpk")
	}

	return ewidArgs{*cfgFlag, year, *asCSV, *asJPK, *correction}, nil
}

// cmdEwid shows the revenue register of a year as a table, a CSV file or a JPK_EWP(4) file.
func cmdEwid(args []string) error {
	a, err := parseEwidArgs(args)
	if err != nil {
		return err
	}

	b, err := openBooks(a.cfg)
	if err != nil {
		return err
	}

	if a.jpk {
		if missing := b.c.JPK.Missing(); len(missing) > 0 {
			return usagef("--jpk needs [jpk] %s in the config", strings.Join(missing, ", "))
		}
	}

	if err := b.readInvoices(); err != nil {
		return err
	}

	rows, notes, unrated := register.Rows(b.c, b.invs, a.year, b.pln)
	b.found = append(b.found, finding.AsWarnings("rates", notes)...)

	// a JPK or CSV register must not leave revenue out
	if len(unrated) > 0 && (a.jpk || a.csv) {
		return fmt.Errorf("no NBP rate yet for %s, so the register would leave their revenue out; "+
			"nothing written, try again once NBP has published it", strings.Join(unrated, ", "))
	}

	out := newReport(os.Stdout)
	switch {
	case a.jpk:
		purpose := 1
		if a.correction {
			purpose = 2
		}

		data, err := register.JPK(b.c, rows, a.year, purpose, clock())
		if err != nil {
			return err
		}

		_, _ = out.Write(data)
	case a.csv:
		data, err := register.CSV(rows)
		if err != nil {
			return err
		}
		_, _ = out.Write(data)
	default:
		printEwid(out, b.c, rows, a.year)
	}

	if err := out.flush(); err != nil {
		return err
	}

	if slices.ContainsFunc(b.found, func(f finding.Finding) bool { return f.Level == finding.Warn }) {
		errs := newReport(os.Stderr) // stderr, so the findings stay out of the CSV and the XML
		printFindings(errs, b.found, finding.Warn)

		if err := errs.flush(); err != nil {
			return err
		}
	}

	if len(unrated) > 0 {
		return errFailed // the table is short of the invoices the warning names
	}

	return nil
}

// printEwid writes the register as a table with a total row; rows may be empty.
func printEwid(w *report, c config.Config, rows []register.Row, year int) {
	w.println(paint(w, bold, fmt.Sprintf("ryczalt ewid %d", year)))
	subtitle := fmt.Sprintf("ewidencja przychodow, %d entries; --csv for a spreadsheet, --jpk for JPK_EWP(4)\n", len(rows))
	w.println(paint(w, dim, subtitle))

	if len(rows) == 0 {
		w.println("No revenue in the year.")
		return
	}

	const colLp, colEntered, colDoc, colKSeF, colBuyer = 0, 1, 3, 4, 5
	table := [][]string{
		{"Lp", "Entered", "Revenue", "Document", "KSeF number", "Buyer", "Revenue at " + c.Rate + "%, PLN"},
	}

	var total int64
	late, noVAT := make([]bool, len(rows)), make([]bool, len(rows))
	for i, r := range rows {
		table = append(table, []string{
			strconv.Itoa(r.Lp), r.Entered.Format(time.DateOnly), r.Revenue.Format(time.DateOnly),
			r.Doc, cmp.Or(r.KSeF, "-"), cmp.Or(r.Shown, "-"), money.Text(money.Amount{Grosze: r.Grosze, Status: money.Official}),
		})
		total += r.Grosze

		late[i] = r.Late()
		noVAT[i] = r.Buyer != "" && !r.VAT

		if !colours(w) { // no colour to flag the cells with: mark them
			if late[i] {
				table[i+1][colEntered] += "*"
			}
			if noVAT[i] {
				table[i+1][colBuyer] += "*"
			}
		}
	}

	table = append(table, []string{"", "", "", "", "", "total", money.Text(money.Amount{Grosze: total, Status: money.Official})})

	right := []bool{true, false, false, false, false, false, true}
	printTable(w, table, right, func(row, col int) string {
		switch {
		case row == 0 || row == len(table)-1:
			return bold
		case table[row][col] == "-":
			return dim
		case col == colEntered && late[row-1], col == colBuyer && noVAT[row-1]:
			return yellow
		case col == colLp, col == colEntered, col == colKSeF:
			return dim
		case col == colDoc:
			return cyan
		}

		return ""
	})

	printEwidLegend(w, late, noVAT)
}

// printEwidLegend explains the marks on the table: a row entered late, and a buyer without
// a VAT number. A mark is explained only when a row carries it.
func printEwidLegend(w *report, late, noVAT []bool) {
	var legend []string
	if slices.Contains(late, true) {
		legend = append(legend, "entered after the 20th of the next month (par. 6)")
	}
	if slices.Contains(noVAT, true) {
		legend = append(legend, "buyer named without a VAT number (ryczalt check)")
	}

	if len(legend) == 0 {
		return
	}

	mark := paint(w, yellow, "yellow")
	if !colours(w) {
		mark = "*"
	}

	w.println("\n" + mark + paint(w, dim, ": "+strings.Join(legend, "; ")))
}
