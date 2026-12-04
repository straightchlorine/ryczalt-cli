package rules

import (
	"math/big"
	"os"
	"slices"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

func TestRuleTable(t *testing.T) {
	for y, keys := range rules {
		for k, r := range keys {
			if _, ok := new(big.Rat).SetString(r.value); !ok || r.source == "" || r.status == money.Unknown {
				t.Errorf("rules %d %s: want a decimal value, a source and a known status, got %+v", y, k, r)
			}
		}
	}
}

func TestStaleRules(t *testing.T) {
	withForecast2099(t)

	cases := []struct {
		name string
		at   time.Time
		want []string
	}{
		{"2026 is complete", time.Date(2026, 6, 1, 12, 0, 0, 0, calendar.Warsaw), nil},
		{"January is a grace month", time.Date(2027, 1, 31, 12, 0, 0, 0, calendar.Warsaw), nil},
		{"February 2027, health wage not out", time.Date(2027, 2, 1, 12, 0, 0, 0, calendar.Warsaw),
			[]string{"2027 health_wage is unknown"}},
		{"February 2099, a forecast and two missing figures", time.Date(2099, 2, 1, 12, 0, 0, 0, calendar.Warsaw),
			[]string{"2099 minimum_wage is unknown", "2099 forecast_wage is forecast", "2099 health_wage is unknown"}},
	}

	for _, c := range cases {
		if got := staleRules(c.at); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// withForecast2099 adds a made-up year with a forecast figure, which the real
// table does not hold, for the length of the test.
func withForecast2099(t *testing.T) {
	t.Helper()
	rules[2099] = map[string]rule{"forecast_wage": {"10033", money.Forecast, "test"}}
	t.Cleanup(func() { delete(rules, 2099) })
}

// The yearly reminder runs only on request (RYCZALT_CHECK_FRESH=1), e.g.
// from a cron job, so it does not block an unrelated release.
func TestRulesFresh(t *testing.T) {
	if os.Getenv("RYCZALT_CHECK_FRESH") == "" {
		t.Skip("set RYCZALT_CHECK_FRESH=1 to check this year's figures are in")
	}
	for _, s := range staleRules(time.Now().In(calendar.Warsaw)) {
		t.Errorf("rules %s: enter the official figure (see the comment on rules)", s)
	}
}

// The 2027 forecast wage is official (M.P. 2026 poz. 1098). The 2027 health
// wage is not in the table.
func TestRules2027(t *testing.T) {
	if r := rules[2027]["forecast_wage"]; r.value != "10033" || r.status != money.Official || r.source != "M.P. 2026 poz. 1098" {
		t.Errorf("forecast_wage 2027: %+v", r)
	}

	if _, st := Lookup(2027, "health_wage"); st != money.Unknown {
		t.Errorf("health_wage 2027 is %v, want unknown", st)
	}
}
