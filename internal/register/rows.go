// Package register is the revenue register (ewidencja przychodów): its rows
// from a year's invoices, as a CSV file and as a JPK_EWP(4) file, both as
// bytes. It knows no commands and no terminal.
package register

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// Row is one entry of the ewidencja przychodów (rozporządzenie MF of
// 6 Sep 2025, Dz.U. 2025 poz. 1294; JPK_EWP(4)). It carries one rate.
type Row struct {
	Lp      int       // the row number, from 1
	Entered time.Time // data wpisu
	Revenue time.Time // data uzyskania przychodu
	KSeF    string    // numer KSeF; "" when the archive holds none
	Doc     string    // numer dowodu
	Country string    // country of the buyer's tax id
	Buyer   string    // the buyer's tax id
	Shown   string    // Country and Buyer as archive.Invoice.BuyerText writes them
	VAT     bool      // the buyer's id is a VAT number or NIP
	Grosze  int64     // revenue in PLN, in grosze
	Rate    string    // e.g. "12"
	Note    string    // uwagi
}

// Rows lists the year's revenue by revenue date, then by document number. The
// entry date is the issue date, or the revenue date when that is later, so an
// invoice issued in time meets the deadline of § 6. An invoice whose NBP rate
// cannot be fetched is left out and named in unrated; one dated before the
// business started stays in the register. Each of the two adds a note.
func Rows(c config.Config, invs []archive.Invoice, year int, pln tax.PLNFunc) (rows []Row, notes, unrated []string) {
	for _, inv := range invs {
		d := tax.RevenueDate(c.RevenueBasis, inv)
		if d.Year() != year {
			continue
		}

		if note := tax.BeforeStartNote(c, inv.Number, d); note != "" {
			notes = append(notes, note)
		}

		g, r, err := pln(inv)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s: %v; left out", inv.Number, err))
			unrated = append(unrated, inv.Number)
			continue
		}

		note := ""
		if inv.Currency != "PLN" {
			note = fmt.Sprintf(
				"%s %s x %s, NBP %s of %s",
				inv.Currency,
				inv.Total.FloatString(2),
				r.Mid,
				r.Table,
				r.Date,
			)
		}

		rows = append(rows, Row{
			Entered: later(inv.Issued, d), Revenue: d, KSeF: inv.KSeFNumber, Doc: inv.Number,
			Country: inv.BuyerCode, Buyer: inv.BuyerID, Shown: inv.BuyerText(), VAT: inv.BuyerVAT, Grosze: g, Rate: c.Rate, Note: note,
		})
	}

	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(a.Revenue.Compare(b.Revenue), strings.Compare(a.Doc, b.Doc))
	})

	for i := range rows {
		rows[i].Lp = i + 1
	}

	return rows, notes, unrated
}

// Late says the revenue was entered after the deadline for it.
func (r Row) Late() bool {
	return r.Entered.After(entryDeadline(r.Revenue))
}

// entryDeadline is the last day to enter a revenue: the 20th of the next
// month (§ 6 of the regulation), or the next working day when that is a day off.
func entryDeadline(revenue time.Time) time.Time {
	return calendar.NextMonthDeadline("PL", revenue, 20)
}

// later is the later of a and b.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}
