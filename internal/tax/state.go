package tax

import (
	"fmt"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
)

// Severity is how loud a month's state is: the printing code chooses how to say it.
type Severity int

const (
	SevNone Severity = iota // nothing to flag
	SevOK                   // settled
	SevInfo                 // worth a note
	SevWarn                 // needs attention soon
	SevFail                 // overdue or missing
)

// MonthState says where a month stands on day today, and how loud to say it.
func MonthState(m Month, today time.Time) (text string, sev Severity) {
	if m.Suspended && !m.Invoiced {
		return "suspended", SevNone
	}

	end := m.Start.AddDate(0, 1, 0)
	invoiceBy := archive.InvoiceDeadline(m.Start)

	var unpaid []string
	if m.ZUSOpen() {
		unpaid = append(unpaid, "zus")
	}
	if m.RyczOwed() {
		unpaid = append(unpaid, "ryczalt")
	}

	late := len(unpaid) > 0 && today.After(m.Due)
	switch {
	case today.Before(end):
		if m.ZUSPaid > 0 && !m.ZUSOpen() {
			return "in progress, zus paid", SevNone
		}
		return "in progress", SevNone
	case !m.Invoiced && today.After(invoiceBy):
		if late {
			return "no invoice; zus unpaid", SevFail
		}
		return "no invoice; due by " + invoiceBy.Format(time.DateOnly), SevFail
	case late:
		return strings.Join(unpaid, ", "), SevFail
	case len(unpaid) == 0 && m.Invoiced:
		if last := later(m.ZUSPaidOn, m.RyczPaidOn); last.After(m.Due) {
			return "late, " + last.Format(time.DateOnly), SevWarn
		}
		return "", SevOK
	case !m.Invoiced:
		return "not invoiced yet; due by " + invoiceBy.Format(time.DateOnly), SevInfo
	case today.Equal(m.Due):
		return "due today", SevWarn
	}

	days := int(m.Due.Sub(today).Hours() / 24)
	text = fmt.Sprintf("due in %d days", days)
	if days == 1 {
		text = "due tomorrow"
	}

	if m.ZUSPaid > 0 && !m.ZUSOpen() {
		text += ", zus paid"
	}

	if days <= 7 {
		return text, SevWarn
	}

	return text, SevNone
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}
