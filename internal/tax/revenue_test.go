package tax

import (
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
)

func TestRevenuePLN(t *testing.T) {
	cases := []struct {
		name     string
		currency string
		total    *big.Rat
		mid      string
		lookupAt error // what the rate lookup fails with
		want     int64
		asked    []string
		wantErr  string
	}{
		// 3333 x 4.3955 = 14 650.2015
		{"converts at the rate of the revenue date", "EUR", big.NewRat(3333, 1), "4.3955", nil, 1465020, []string{"EUR 2026-10-31"}, ""},
		// 10.00 x 4.4555 = 44.555: half a grosze rounds up, where cutting it off would give 44.55
		{"rounds half a grosze up", "EUR", big.NewRat(10, 1), "4.4555", nil, 4456, []string{"EUR 2026-10-31"}, ""},
		{"takes an invoice in PLN as it is", "PLN", big.NewRat(3333, 1), "4.3955", nil, 333300, nil, ""},
		{"passes on the error of the lookup", "EUR", big.NewRat(3333, 1), "", errors.New("not published yet"), 0, []string{"EUR 2026-10-31"}, "not published yet"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var asked []string
			rate := func(currency string, revenue time.Time) (nbp.Rate, error) {
				asked = append(asked, currency+" "+revenue.Format(time.DateOnly))
				if c.lookupAt != nil {
					return nbp.Rate{}, c.lookupAt
				}

				return nbp.Rate{Mid: c.mid, Table: "212/A/NBP/2026", Date: "2026-10-30"}, nil
			}
			inv := archive.Invoice{
				Number:     "INV-11",
				Issued:     time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				ServiceEnd: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC),
				Currency:   c.currency,
				Total:      c.total,
			}

			g, r, err := RevenuePLN(inv, "period_end", rate)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("got error %v, want %q", err, c.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}

			if g != c.want {
				t.Errorf("got %d grosze, want %d", g, c.want)
			}

			// the rate is looked up for the revenue date, not the issue date
			if !slices.Equal(asked, c.asked) {
				t.Errorf("rate lookups: %q, want %q", asked, c.asked)
			}

			if c.wantErr == "" && len(c.asked) > 0 && (r.Table != "212/A/NBP/2026" || r.Date != "2026-10-30") {
				t.Errorf("rate %+v", r)
			}
		})
	}
}

func TestRevenueDate(t *testing.T) {
	end := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	early := archive.Invoice{Issued: time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC), ServiceEnd: end}
	late := archive.Invoice{Issued: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), ServiceEnd: end}
	cases := []struct {
		basis string
		inv   archive.Invoice
		want  string
	}{
		{"period_end", early, "2026-10-31"},
		{"period_end", late, "2026-10-31"},
		{"service", early, "2026-10-28"}, // issued before the work ended
		{"service", late, "2026-10-31"},
	}

	for _, c := range cases {
		if got := RevenueDate(c.basis, c.inv).Format(time.DateOnly); got != c.want {
			t.Errorf("%s, issued %s: got %s, want %s", c.basis, c.inv.Issued.Format(time.DateOnly), got, c.want)
		}
	}
}
