package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// invoifyDay reads a date from an Invoify file and returns that calendar
// day at midnight UTC. Invoify writes a timestamp, read as a Warsaw day, and
// the day as "December 1, 2026" once the PDF is made. A plain "2006-01-02" is
// accepted too.
func invoifyDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)

	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return calendar.WarsawDay(t), true
	}

	for _, layout := range []string{"January 2, 2006", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}

// customInput is one custom field of an Invoify party.
type customInput struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// MaxLateMonths is how many months after the work an invoice may be issued
// and still be read as work for the month its period sentence names.
const MaxLateMonths = 3

// ReadDraft reads an Invoify export, which has no field for the service date.
// The work ends on the last day of the month the hand-typed period sentence in
// the payment terms names, when that month is the issue month or one of the
// MaxLateMonths before it, else on the last day of the month before the issue
// date. Only the sentence's month is trusted, never its day. The findings hold a
// finding.Info when the sentence is not used and a finding.Check when it moves
// the work off the month before the issue date, and are nil otherwise. The
// result has no Source; the caller sets it.
func ReadDraft(b []byte) (Invoice, []finding.Finding, error) {
	var j struct {
		Receiver struct {
			Country      string        `json:"country"`
			CustomInputs []customInput `json:"customInputs"`
		} `json:"receiver"`
		Details struct {
			InvoiceNumber string      `json:"invoiceNumber"`
			InvoiceDate   string      `json:"invoiceDate"`
			PaymentTerms  string      `json:"paymentTerms"`
			Currency      string      `json:"currency"`
			TotalAmount   json.Number `json:"totalAmount"`
		} `json:"details"`
	}

	if err := json.Unmarshal(b, &j); err != nil {
		return Invoice{}, nil, draftError(err)
	}

	d := j.Details
	number := strings.TrimSpace(d.InvoiceNumber)
	if number == "" {
		return Invoice{}, nil, fmt.Errorf("no invoice number")
	}

	issued, ok := invoifyDay(d.InvoiceDate)
	if !ok {
		return Invoice{}, nil, fmt.Errorf("invoice date %q is not a date Invoify writes", d.InvoiceDate)
	}

	total, ok := new(big.Rat).SetString(d.TotalAmount.String())
	if !ok {
		return Invoice{}, nil, fmt.Errorf("no total amount")
	}

	currency := strings.ToUpper(strings.TrimSpace(d.Currency))
	if !currencyCode.MatchString(currency) {
		return Invoice{}, nil, fmt.Errorf("currency %q is not a three-letter code", d.Currency)
	}

	inv := Invoice{
		Number:     number,
		Issued:     issued,
		ServiceEnd: time.Date(issued.Year(), issued.Month(), 0, 0, 0, 0, 0, time.UTC),
		Currency:   currency,
		Total:      total,
	}

	var found []finding.Finding
	if m := periodSentence.FindStringSubmatch(d.PaymentTerms); m != nil {
		to, err := time.Parse(periodMonth, m[1])
		late := -1 // not a month the sentence may name
		if err == nil {
			late = (issued.Year()-to.Year())*12 + int(issued.Month()) - int(to.Month())
		}

		if late >= 0 && late <= MaxLateMonths {
			usual := inv.ServiceEnd
			inv.ServiceEnd = time.Date(to.Year(), to.Month()+1, 0, 0, 0, 0, 0, time.UTC)
			if !inv.ServiceEnd.Equal(usual) {
				found = append(found, finding.Finding{Level: finding.Check, Group: "drafts",
					Text: fmt.Sprintf("the payment terms say %q, so the work counts for %s "+
						"and not for %s, the month before the invoice date %s; if the sentence is left over from an earlier "+
						"invoice, correct it", m[0], inv.ServiceEnd.Format("2006-01"), usual.Format("2006-01"),
						issued.Format(time.DateOnly))})
			}
		} else {
			found = append(found, finding.Finding{Level: finding.Info, Group: "drafts",
				Text: fmt.Sprintf("the payment terms say %q, the invoice is dated %s; "+
					"counting the work as %s instead", m[0], issued.Format(time.DateOnly), inv.ServiceEnd.Format("2006-01"))})
		}
	}

	inv.setBuyer(j.Receiver.Country, j.Receiver.CustomInputs)

	return inv, found, nil
}

// draftError explains in plain words, as ksef-cli does, which field of a draft
// has the wrong kind of value. Any other error passes through.
func draftError(err error) error {
	var wrong *json.UnmarshalTypeError
	if !errors.As(err, &wrong) {
		return err
	}

	kind, _, _ := strings.Cut(wrong.Value, " ")
	given := "a " + kind
	switch kind {
	case "array", "object":
		given = "an " + kind
	case "bool":
		given = "true or false"
	}

	if wrong.Field == "" {
		return fmt.Errorf("not an Invoify draft: a JSON object is expected, but the file holds %s", given)
	}

	return fmt.Errorf("not an Invoify draft: the field %s is of the wrong kind (%s given)", wrong.Field, given)
}

const (
	invoifyDate = "2006-01-02T15:04:05.000Z"
	periodDay   = "02 January 2006" // the dates of the period sentence
	periodMonth = "January 2006"    // the month of its "to" date, the only part that is read
)

var (
	// the sentences of a draft that "ryczalt new" rewrites for the new month
	rateSentence   = regexp.MustCompile(`exchange rate on \d{2}\.\d{2}\.\d{4}: [\d.]+ PLN`)
	periodSentence = regexp.MustCompile(`from \d{2} [A-Z][a-z]+ \d{4} to \d{2} ([A-Z][a-z]+ \d{4})`)
)

// LatestDraft returns the path of the invoice.json of the newest month folder
// before folder (a YYYY-MM name) that ReadDraft can read, to copy the next
// invoice from.
func LatestDraft(root, folder string) (string, error) {
	months, err := monthDirs(root)
	if err != nil {
		return "", err
	}

	for _, m := range slices.Backward(months) {
		if m.err != nil || m.name >= folder {
			continue
		}

		p := filepath.Join(root, m.name, DraftName)
		if b, err := os.ReadFile(p); err == nil {
			if _, _, err := ReadDraft(b); err == nil {
				return p, nil
			}
		}
	}

	return "", fmt.Errorf("no %s before %s in %s to start from", DraftName, folder, root)
}

// DraftFields are the dates and amounts NextDraft writes into a new draft.
type DraftFields struct {
	Issued      time.Time // the invoice date; UTC
	Due         time.Time // the payment due date; UTC
	ServiceFrom time.Time // the first day of the service period; UTC
	ServiceTo   time.Time // the last day of the service period; UTC
	RateDate    string    // the day of the NBP exchange rate, YYYY-MM-DD
	PLN         int64     // the invoice total in PLN, in grosze
}

// NextDraft copies the template's Invoify JSON with the number, dates,
// exchange rate sentence and period sentence of the new month filled in; other
// fields keep their values. The notes name each sentence that was not found and
// must be added by hand.
func NextDraft(tmpl []byte, number string, f DraftFields) ([]byte, []string, error) {
	dec := json.NewDecoder(bytes.NewReader(tmpl))
	dec.UseNumber() // keep every number exactly as written
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, nil, err
	}

	d, ok := doc["details"].(map[string]any)
	if !ok {
		return nil, nil, errors.New("template has no details")
	}

	var notes []string
	d["invoiceNumber"] = number
	d["invoiceDate"] = f.Issued.Format(invoifyDate)
	d["dueDate"] = f.Due.Format(invoifyDate)

	published, err := time.Parse(time.DateOnly, f.RateDate)
	if err != nil {
		return nil, nil, fmt.Errorf("the exchange rate date %q is not a date like 2026-10-30", f.RateDate)
	}

	rateText := fmt.Sprintf("exchange rate on %s: %s PLN", published.Format("02.01.2006"), money.Decimal(f.PLN))

	items, _ := d["items"].([]any)

	var first map[string]any
	if len(items) > 0 {
		first, _ = items[0].(map[string]any)
	}

	if desc, _ := first["description"].(string); rateSentence.MatchString(desc) {
		first["description"] = rateSentence.ReplaceAllString(desc, rateText)
	} else {
		notes = append(notes, "the first item's description has no exchange rate sentence; add the PLN amount by hand")
	}

	periodText := "from " + f.ServiceFrom.Format(periodDay) + " to " + f.ServiceTo.Format(periodDay)
	if terms, _ := d["paymentTerms"].(string); periodSentence.MatchString(terms) {
		d["paymentTerms"] = periodSentence.ReplaceAllString(terms, periodText)
	} else {
		notes = append(notes, "payment terms have no service period sentence; add it by hand")
	}

	out, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, err
	}

	return append(out, '\n'), notes, nil
}
