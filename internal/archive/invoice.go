// Package archive is the invoice archive on disk: the month folders with their
// Invoify drafts, FA(3) XML files and KSeF receipts, read into invoices, and the
// findings about them. It calculates no tax, reads no NBP rates and prints nothing.
package archive

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
)

// Invoice is one issued invoice as the archive records it.
type Invoice struct {
	folder     string    // YYYY-MM folder it was found in
	Source     string    // file the data comes from, relative to the archive
	Number     string    // P_2
	Issued     time.Time // P_1
	ServiceEnd time.Time // P_6_Do, else P_6, else P_1; for invoice.json see ReadDraft
	Currency   string    // KodWaluty, upper case
	Total      *big.Rat  // P_15; readFA rejects an invoice that charges VAT, so it is also the net revenue
	KSeFNumber string    // from the UPO or .ksef/meta.json; "" if neither has one
	ksefMode   string    // TrybWysylki from the UPO: Online or Offline
	BuyerCode  string    // country of the buyer's tax id, e.g. DE; "" if unknown
	BuyerID    string    // the buyer's tax id without the country prefix; "" if none
	BuyerVAT   bool      // BuyerID is a NIP or an EU VAT number, not some other id (NrID)
	noBuyerID  string    // country of a buyer with no id at all (BrakID); "" if it has one or the country is unknown
	badVAT     string    // a VAT field that is not a VAT number (no country prefix, or a malformed one), as typed; "" if none
	noReceipt  bool      // a ksef-*.xml with no KSeF number, counted as issued; Read has warned
	fromDraft  bool      // read from an Invoify invoice.json
}

// BuyerText is the buyer's id as people write it: DE123456789 for a VAT
// number, "DE HRB 12345" for another kind of id.
func (inv Invoice) BuyerText() string {
	switch {
	case inv.BuyerID == "":
		return ""
	case inv.BuyerVAT || inv.BuyerCode == "":
		return inv.BuyerCode + inv.BuyerID
	}

	return inv.BuyerCode + " " + inv.BuyerID
}

// currencyCode is a three-letter currency code, as FA(3) and Invoify write it.
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// differ names the fields in which two records of one invoice disagree: issue
// date, service end, currency and total, or "" when they agree. Total must not
// be nil in either.
func differ(a, b Invoice) string {
	var d []string
	if !a.Issued.Equal(b.Issued) {
		d = append(d, fmt.Sprintf("issue date (%s vs %s)",
			a.Issued.Format(time.DateOnly), b.Issued.Format(time.DateOnly)))
	}
	if !a.ServiceEnd.Equal(b.ServiceEnd) {
		d = append(d, fmt.Sprintf("service end (%s vs %s)",
			a.ServiceEnd.Format(time.DateOnly), b.ServiceEnd.Format(time.DateOnly)))
	}

	if a.Currency != b.Currency {
		d = append(d, fmt.Sprintf("currency (%s vs %s)", a.Currency, b.Currency))
	}
	if a.Total.Cmp(b.Total) != 0 {
		d = append(
			d,
			fmt.Sprintf("total (%s vs %s)", a.Total.FloatString(2), b.Total.FloatString(2)),
		)
	}

	return strings.Join(d, ", ")
}

// UnsentDrafts are the invoices read from an invoice.json that have no KSeF
// number and were issued from the KSeF start on: the ones still to send.
func UnsentDrafts(invs []Invoice) []Invoice {
	var todo []Invoice
	for _, inv := range invs {
		if inv.KSeFNumber != "" || inv.Issued.Before(ksefStart) {
			continue
		}

		if inv.fromDraft {
			todo = append(todo, inv)
		}
	}

	return todo
}

// NextNumber is the number of the new invoice: number when given, else the
// previous invoice's with its month of issue replaced by folder.
func NextNumber(prev Invoice, number, folder string) (string, error) {
	if number != "" {
		return number, nil
	}

	prevFolder := prev.Issued.Format("2006-01")
	if !strings.Contains(prev.Number, prevFolder) {
		return "", fmt.Errorf("cannot tell the next number from %s; give --number", prev.Number)
	}

	return strings.Replace(prev.Number, prevFolder, folder, 1), nil
}
