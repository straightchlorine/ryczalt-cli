package archive

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
)

// day parses a YYYY-MM-DD date.
func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

// summary is one line per invoice with the fields the tests compare.
func summary(got []Invoice) string {
	var lines []string
	for _, i := range got {
		lines = append(lines, strings.Join([]string{i.Number, i.Issued.Format("2006-01-02"),
			i.ServiceEnd.Format("2006-01-02"), i.Currency, i.Total.FloatString(2), i.Source, i.KSeFNumber, i.ksefMode}, " "))
	}

	return strings.Join(lines, "\n")
}

// findingsText is one line per finding: level, group and text.
func findingsText(fs []finding.Finding) string {
	var lines []string
	for _, f := range fs {
		lines = append(lines, string(f.Level)+" "+f.Group+" "+f.Text)
	}

	return strings.Join(lines, "\n")
}

// draftSpec is what a test sets in an Invoify draft; the currency is EUR and
// the total 3333.
type draftSpec struct {
	number, date, terms, country string
	fields                       []customInput
}

// draftJSON is an Invoify draft built from spec.
func draftJSON(t *testing.T, spec draftSpec) []byte {
	t.Helper()

	b, err := json.Marshal(map[string]any{
		"receiver": map[string]any{"country": spec.country, "customInputs": spec.fields},
		"details": map[string]any{
			"invoiceNumber": spec.number, "invoiceDate": spec.date, "currency": "EUR", "totalAmount": 3333,
			"paymentTerms": spec.terms,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return b
}
