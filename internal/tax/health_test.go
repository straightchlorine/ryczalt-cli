package tax

import (
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

func TestHealthCliff(t *testing.T) {
	c := ryczaltConfig(t, "12")
	today := day(t, "2026-11-25")

	cliff := func(eurCents int64) (finding.Finding, bool) {
		var invs []archive.Invoice
		for m := 1; m <= 10; m++ {
			start := time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
			invs = append(invs, archive.Invoice{Number: start.Format("INV-2006-01"), Issued: start.AddDate(0, 1, 0),
				ServiceEnd: start.AddDate(0, 1, -1), Currency: "EUR", Total: money.Rat(eurCents)})
		}

		months, _ := BuildYear(c, invs, nil, 2026, today, flatPLN(c))

		return HealthCliff(c, months, nil, 2026, today)
	}

	cases := []struct {
		name     string
		eurCents int64
		wantAll  []string // the finding's text holds all of these; none means no finding
	}{
		// 3333 EUR a month is 13 332 PLN: a year-end base of about 155k, far from both lines
		{"far from both lines", 333300, nil},
		// 6175 EUR a month is 24 700 PLN: a year-end base of about 291k, less than a month short of 300k
		{"just below 300k", 617500, []string{"below the 300k line"}},
		// 6400 EUR a month is 25 600 PLN: a year-end base of about 302k, just over 300k
		{"just above 300k", 640000, []string{"only", "above the 300k line"}},
	}

	for _, tc := range cases {
		f, ok := cliff(tc.eurCents)
		if ok != (tc.wantAll != nil) {
			t.Errorf("%s: warned %v, text %q", tc.name, ok, f.Text)
			continue
		}

		for _, want := range tc.wantAll {
			if !strings.Contains(f.Text, want) {
				t.Errorf("%s: want %q in %q", tc.name, want, f.Text)
			}
		}
	}
}
