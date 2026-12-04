package register

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// CSV is the register as a CSV file, with one column for each ryczałt rate.
// Every Row.Rate must be one of rules.RyczaltRates, or the amount appears only
// under Ogółem.
func CSV(rows []Row) ([]byte, error) {
	var b bytes.Buffer
	cw := csv.NewWriter(&b)

	head := []string{
		"Lp.", "Data wpisu", "Data uzyskania przychodu", "Numer KSeF", "Numer dowodu",
		"Identyfikator podatkowy kontrahenta",
	}

	for _, r := range rules.RyczaltRates {
		head = append(head, r+"%")
	}

	if err := cw.Write(append(head, "Ogółem", "Uwagi")); err != nil {
		return nil, err
	}

	for _, r := range rows {
		rec := []string{
			strconv.Itoa(r.Lp), r.Entered.Format(time.DateOnly), r.Revenue.Format(time.DateOnly),
			r.KSeF, r.Doc, r.Shown,
		}

		for _, rate := range rules.RyczaltRates {
			v := ""
			if rate == r.Rate {
				v = money.Decimal(r.Grosze)
			}
			rec = append(rec, v)
		}

		if err := cw.Write(append(rec, money.Decimal(r.Grosze), r.Note)); err != nil {
			return nil, err
		}
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		return nil, err
	}

	return b.Bytes(), nil
}
