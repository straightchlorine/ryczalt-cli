package tax

import (
	"fmt"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
)

// SheetFindings are the warnings about a year's figures that year and forms
// both give: invoices left out, months without an invoice, ZUS not recorded.
func SheetFindings(c config.Config, s YearSheet, pays []payments.Payment) []finding.Finding {
	var out []finding.Finding
	if len(s.Unrated) > 0 {
		out = append(out, finding.Finding{Level: finding.Warn, Group: "rates", Text: fmt.Sprintf(
			"no NBP rate yet for %s: their revenue is unknown, so revenue, tax and the "+
				"settlements that depend on it show n/a", strings.Join(s.Unrated, ", "))})
	}
	if len(s.idle) > 0 {
		out = append(out, finding.Finding{Level: finding.Warn, Group: "invoices", Text: fmt.Sprintf(
			"no invoice for %s, and its deadline has passed: counted as a month without revenue",
			MonthRanges(s.idle, s.Year))})
	}

	// last December's ZUS is paid in January and deducted this year
	dec := time.Date(s.Year-1, 12, 1, 0, 0, 0, 0, time.UTC)
	_, _, social := payments.PaidFor(pays, dec, "social")
	_, _, health := payments.PaidFor(pays, dec, "health")
	decInsured := insured(c, dec)

	switch {
	case decInsured && !social && !health:
		out = append(out, finding.Finding{Level: finding.Warn, Group: "payments", Text: fmt.Sprintf(
			"nothing recorded for %d-12: its ZUS, paid in January %d, is deducted in %d; "+
				"record it, e.g. ryczalt paid %d-12 social AMOUNT --on %d-01-20 (and health)",
			s.Year-1, s.Year, s.Year, s.Year-1, s.Year)})
	case s.Months > 0 && s.SocialPaid+s.HealthPaid == 0:
		out = append(out, finding.Finding{Level: finding.Warn, Group: "payments", Text: fmt.Sprintf(
			"no social or health contribution recorded as paid in %d: nothing is deducted; "+
				"record them, e.g. ryczalt paid %d-01 social AMOUNT --on %d-02-20 (and health)",
			s.Year, s.Year, s.Year)})
	}

	return out
}
