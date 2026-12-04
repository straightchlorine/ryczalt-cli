package tax

import (
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// The warning about last December's ZUS applies only to an insured December.
// A suspended one, or one before the business began, has no ZUS to record.
func TestSheetFindingsDecember(t *testing.T) {
	base := config.Config{BusinessStart: day(t, "2025-06-01")}
	suspended := base
	suspended.SuspendedFrom, suspended.SuspendedUntil = day(t, "2025-12-01"), day(t, "2025-12-01")
	started := config.Config{BusinessStart: day(t, "2026-01-01")}
	s := YearSheet{Year: 2026, Months: 12, SocialPaid: 100}

	cases := []struct {
		name string
		cfg  config.Config
		want bool
	}{
		{"insured", base, true},
		{"suspended", suspended, false},
		{"not begun", started, false},
	}

	for _, c := range cases {
		found := SheetFindings(c.cfg, s, nil)
		if got := len(found) == 1 && strings.Contains(found[0].Text, "nothing recorded for 2025-12"); got != c.want {
			t.Errorf("%s: warned %v, want %v: %v", c.name, got, c.want, found)
		}
	}
}
