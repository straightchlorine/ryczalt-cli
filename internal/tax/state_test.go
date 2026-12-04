package tax

import (
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

func TestMonthState(t *testing.T) {
	m := Month{Start: day(t, "2026-10-01"), Invoiced: true, Due: day(t, "2026-11-20")}
	cases := []struct {
		today, text string
		level       Severity
	}{
		{"2026-10-31", "in progress", SevNone},
		{"2026-11-01", "due in 19 days", SevNone},
		{"2026-11-13", "due in 7 days", SevWarn},
		{"2026-11-20", "due today", SevWarn},
		{"2026-11-21", "zus, ryczalt", SevFail},
	}

	for _, c := range cases {
		if text, level := MonthState(m, day(t, c.today)); text != c.text || level != c.level {
			t.Errorf("%s: got %q %v, want %q %v", c.today, text, level, c.text, c.level)
		}
	}

	m.Invoiced = false
	if text, level := MonthState(m, day(t, "2026-11-15")); level != SevInfo || !strings.Contains(text, "2026-11-16") {
		t.Errorf("15 Nov 2026 is a Sunday, so the invoice is due on Monday the 16th: got %q %v", text, level)
	}
}

func TestMonthStateWithPayments(t *testing.T) {
	m := Month{
		Start: day(t, "2026-10-01"), Invoiced: true, Due: day(t, "2026-11-20"),
		Social:  money.Amount{Grosze: 42086, Status: money.Official},
		Health:  money.Amount{Grosze: 83058, Status: money.Official},
		FPFS:    money.Amount{Grosze: 0, Status: money.Official},
		Ryczalt: money.Amount{Grosze: 175800, Status: money.Official},
	}

	paid := m
	paid.ZUSPaid, paid.ZUSPaidOn = 125144, day(t, "2026-11-18")
	paid.RyczPaid, paid.RyczPaidOn = true, day(t, "2026-11-20")
	lateRycz := paid
	lateRycz.RyczPaidOn = day(t, "2026-11-24")

	partial := m
	partial.ZUSPaid = 42086 // social only
	partial.RyczPaid, partial.RyczPaidOn = true, day(t, "2026-11-20")
	zusOnly := m
	zusOnly.ZUSPaid, zusOnly.ZUSPaidOn = 125144, day(t, "2026-11-18")

	cases := []struct {
		name  string
		m     Month
		today string
		text  string
		level Severity
	}{
		{"nothing paid, past due", m, "2026-11-21", "zus, ryczalt", SevFail},
		{"all paid on time", paid, "2026-11-25", "", SevOK},
		{"ryczalt paid late", lateRycz, "2026-11-25", "late, 2026-11-24", SevWarn},
		{"health missing", partial, "2026-11-21", "zus", SevFail},
		{"zus paid early", zusOnly, "2026-11-19", "due tomorrow, zus paid", SevWarn},
		{"all paid before due", paid, "2026-11-20", "", SevOK},
	}

	for _, c := range cases {
		if text, level := MonthState(c.m, day(t, c.today)); text != c.text || level != c.level {
			t.Errorf("%s: got %q %v, want %q %v", c.name, text, level, c.text, c.level)
		}
	}
}
