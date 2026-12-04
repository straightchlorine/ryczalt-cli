package tax

import (
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// The field numbers of PIT-28(28) are those of the 12% rate, so any other rate
// sets RateUnmapped.
func TestViewFormsRateUnmapped(t *testing.T) {
	cases := []struct {
		rate string
		want bool
	}{
		{"12", false},
		{"15", true},
		{"8.5", true},
	}

	for _, c := range cases {
		cfg := ryczaltConfig(t, c.rate)
		months, _ := BuildYear(cfg, nil, nil, 2026, day(t, "2027-03-01"), flatPLN(cfg))
		s := SettleYear(cfg, months, nil, 2026, day(t, "2027-03-01"))

		if got := ViewForms(cfg, s, months, nil).PIT.RateUnmapped; got != c.want {
			t.Errorf("%s%%: unmapped %v, want %v", c.rate, got, c.want)
		}
	}
}

// When the health_wage of the year is a forecast, the settlement fields 23 to
// 29 are forecasts too and print with the ~ of one, once.
func TestViewFormsForecastHealth(t *testing.T) {
	c := ryczaltConfig(t, "12")
	sheet := func(st money.Status) YearSheet {
		return YearSheet{
			Year: 2026, Months: 12, Bracket: 1,
			HealthYearBase: money.Amount{Grosze: 11074368, Status: st},
			HealthYear:     money.Amount{Grosze: 996693, Status: st},
			HealthMonthly:  996000, HealthSettle: 693,
		}
	}

	cases := []struct {
		name   string
		status money.Status
		est    *YearEstimate
		prefix string
	}{
		{"a forecast year", money.Forecast, nil, "~"},
		{"a forecast year that is also estimated", money.Forecast, &YearEstimate{Sheet: sheet(money.Forecast)}, "~"},
		{"an official year", money.Official, nil, ""},
	}

	for _, tc := range cases {
		forms := ViewForms(c, sheet(tc.status), nil, tc.est)
		if len(forms.DRA.Settlement) == 0 {
			t.Fatalf("%s: no settlement fields", tc.name)
		}

		for _, f := range forms.DRA.Settlement {
			if got := strings.HasPrefix(f.Value, "~"); got != (tc.prefix == "~") || strings.HasPrefix(f.Value, "~~") {
				t.Errorf("%s: field %s is %q", tc.name, f.No, f.Value)
			}
		}
	}
}
