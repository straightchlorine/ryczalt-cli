package rules

import (
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// Expected figures are the ones ZUS and biznes.gov.pl publish for 2026; the
// 2027 amounts follow from the 4950 PLN minimum wage and the 10 033 PLN
// forecast average wage (M.P. 2026 poz. 1098).
func TestContributions(t *testing.T) {
	withForecast2099(t)

	phaseOf := func(pref bool) Phase {
		if pref {
			return PhasePreferential
		}
		return PhaseFull
	}

	social := func(y int, pref, chor bool) money.Amount {
		s, _ := SocialMonthly(y, phaseOf(pref), Sickness(chor))
		return s
	}

	fpfs := func(y int, pref bool) money.Amount { _, f := SocialMonthly(y, phaseOf(pref), WithChorobowa); return f }

	cases := []struct {
		name string
		got  money.Amount
		want string
	}{
		{"health base 2026 mid", HealthBase(2026, 1), "9 228.64"},
		{"health 2026 low", HealthMonthly(2026, 0), "498.35"},
		{"health 2026 mid", HealthMonthly(2026, 1), "830.58"},
		{"health 2026 high", HealthMonthly(2026, 2), "1 495.04"},
		{"preferential 2026", social(2026, true, true), "456.18"},
		{"preferential 2026 without chorobowa", social(2026, true, false), "420.86"},
		{"full 2026", social(2026, false, true), "1 788.29"},
		{"full 2026 without chorobowa", social(2026, false, false), "1 649.82"},
		{"FP/FS 2026 full", fpfs(2026, false), "138.47"},
		{"FP/FS 2026 preferential", fpfs(2026, true), "0.00"},
		{"preferential 2027", social(2027, true, true), "469.85"},
		{"full 2027", social(2027, false, true), "1 904.66"},
		{"full 2099 is a forecast", social(2099, false, true), "~1 904.66"},
		{"health 2027 unknown", HealthMonthly(2027, 1), "n/a"},
		{"year without rules", social(2024, true, true), "n/a"},
	}

	for _, c := range cases {
		if got := money.Text(c.got); got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}

	// 2026 full ZUS with chorobowa and FP/FS, as ZUS publishes it.
	if s, f := SocialMonthly(2026, PhaseFull, WithChorobowa); s.Grosze+f.Grosze != 192676 {
		t.Errorf("full 2026 total = %d grosze, want 192676", s.Grosze+f.Grosze)
	}
}

func TestRateBasisPoints(t *testing.T) {
	cases := map[string]int64{"17": 1700, "12.5": 1250, "12": 1200, "8.5": 850, "3": 300}

	for rate, want := range cases {
		if got := RateBasisPoints(rate); got != want {
			t.Errorf("RateBasisPoints(%q) = %d, want %d", rate, got, want)
		}
	}

	for _, rate := range RyczaltRates {
		if RateBasisPoints(rate) == 0 {
			t.Errorf("%s%% is in the list but has no basis points", rate)
		}
	}
}

func TestRateBasisPointsPanics(t *testing.T) {
	for _, rate := range []string{"", "13", "12.50"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("RateBasisPoints(%q) did not panic", rate)
				}
			}()

			RateBasisPoints(rate)
		}()
	}
}

func TestHealthBracket(t *testing.T) {
	cases := map[int64]int{-5: 0, 0: 0, 6000000: 0, 6000001: 1, 30000000: 1, 30000001: 2}

	for base, want := range cases {
		if got := HealthBracket(base); got != want {
			t.Errorf("HealthBracket(%d) = %d, want %d", base, got, want)
		}
	}
}
