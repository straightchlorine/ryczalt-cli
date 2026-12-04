package tax

import "testing"

// A year before the business started has no months, so it is not reported as not over.
func TestYearStateBeforeTheBusinessStarted(t *testing.T) {
	c := ryczaltConfig(t, "12")
	c.BusinessStart = day(t, "2025-06-01")
	today := day(t, "2026-12-31")

	months, _ := BuildYear(c, nil, nil, 2024, today, flatPLN(c))
	v := ViewYear(c, SettleYear(c, months, nil, 2024, today), months, nil, today)

	if want := "no business in 2024: it started 2025-06"; v.State != want {
		t.Errorf("state %q, want %q", v.State, want)
	}

	// a year after the start that is still running keeps its banner
	months, _ = BuildYear(c, nil, nil, 2026, today, flatPLN(c))
	v = ViewYear(c, SettleYear(c, months, nil, 2026, today), months, nil, today)

	if want := "year not over: figures so far, and a year-end estimate"; v.State != want {
		t.Errorf("state %q, want %q", v.State, want)
	}
}
