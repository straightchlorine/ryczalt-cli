package archive

import (
	"fmt"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
)

// CheckInvoices finds what an invoice needs checking: no KSeF number, a late
// send (Offline) or no UPO kept, issue after the deadline, and an EU buyer with
// no usable VAT number. The KSeF findings start at ksefStart. invs must come
// from Read.
func CheckInvoices(invs []Invoice) []finding.Finding {
	var out []finding.Finding
	for _, inv := range invs {
		out = append(out, ksefFindings(inv)...)
		out = append(out, buyerFindings(inv)...)
		out = append(out, deadlineFindings(inv)...)
	}

	return out
}

// ksefFindings are the findings about the KSeF number and receipt of inv.
func ksefFindings(inv Invoice) []finding.Finding {
	switch {
	case inv.Issued.Before(ksefStart):
		return nil // no KSeF number to ask for
	case inv.KSeFNumber == "" && inv.noReceipt:
		return nil // Read has already warned about it
	case inv.KSeFNumber == "":
		return []finding.Finding{{Level: finding.Check, Group: "KSeF",
			Text: inv.Number + ": no KSeF number in the archive (UPO or .ksef/meta.json)"}}
	case inv.ksefMode == "":
		return []finding.Finding{{Level: finding.Info, Group: "KSeF",
			Text: inv.Number + ": no UPO kept, the KSeF number comes from .ksef/meta.json"}}
	case inv.ksefMode == "Offline":
		return []finding.Finding{{Level: finding.Info, Group: "KSeF",
			Text: inv.Number + ": KSeF recorded it as Offline, sent after its issue date"}}
	}

	return nil
}

// buyerFindings are the findings about an EU buyer of inv with no VAT number.
func buyerFindings(inv Invoice) []finding.Finding {
	var ident string
	switch {
	case inv.BuyerID != "" && !inv.BuyerVAT && euVAT[inv.BuyerCode]:
		ident = inv.BuyerText()
	case inv.BuyerID == "" && euVAT[inv.noBuyerID]:
		ident = "nothing (BrakID)"
	}

	if ident == "" {
		return nil
	}

	text := fmt.Sprintf("%s: the EU buyer is identified by %s and not by a VAT number. "+
		"The revenue register needs the buyer's tax identifier, "+
		"and for services to a business in the EU that is its VAT number.",
		inv.Number, ident)

	if inv.badVAT != "" {
		text = fmt.Sprintf("%s: the EU buyer's VAT number %q is not a valid VAT number (two letters of the "+
			"country, then 1 to 12 letters or digits), so it is not read as one and the buyer is identified by %s. "+
			"Write it with the prefix of the country, like DE123456789.",
			inv.Number, inv.badVAT, ident)
	}

	return []finding.Finding{{Level: finding.Check, Group: "invoicing", Text: text}}
}

// deadlineFindings are the findings about an issue of inv after the deadline.
func deadlineFindings(inv Invoice) []finding.Finding {
	by := InvoiceDeadline(inv.ServiceEnd)
	if !inv.Issued.After(by) {
		return nil
	}

	return []finding.Finding{{Level: finding.Check, Group: "invoicing", Text: fmt.Sprintf(
		"%s: issued %s, after the deadline %s (art. 106i ust. 1 ustawy o VAT)",
		inv.Number,
		inv.Issued.Format(time.DateOnly),
		by.Format(time.DateOnly),
	)}}
}

// InvoiceDeadline is the last day to issue an invoice for a service that ended
// on end: the 15th of the next month (art. 106i ust. 1 ustawy o VAT), moved to
// the next working day when it is a day off.
func InvoiceDeadline(end time.Time) time.Time {
	return calendar.NextMonthDeadline("PL", end, 15)
}
