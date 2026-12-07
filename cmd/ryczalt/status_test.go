package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// Five months invoiced at 3333 EUR (13 332.00 PLN each), June not invoiced
// by 15 July, July in progress; payments as below. Worked out by hand:
//   - ryczalt, cumulative from 1 January: 1600 (1599.84), 3200, 4800, 6399, 7999
//   - health: revenue less social passes 60 000 in May (66 660 - 5 x 456.18)
//   - 20 June 2026 is a Saturday, so May is due on Monday 22 June
func TestStatus(t *testing.T) {
	fakeNBPFlat(t)
	files := map[string]string{}
	suffixes := []string{"02", "03", "04", "05", "06"}

	for _, m := range suffixes {
		start := "2026-" + m + "-01"
		end := day(t, start).AddDate(0, 0, -1).Format(time.DateOnly)
		files["2026-"+m+"/INV-"+m+".xml"] = archivetest.FA("INV-"+m, start, end)
	}

	c := config.Config{
		Archive: archivetest.WriteTree(t, files), NIP: archivetest.NIP, Rate: "12", RevenueBasis: "period_end",
		BusinessStart: day(t, "2026-01-01"), PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true,
	}
	today := day(t, "2026-07-20")

	invs, found, err := archive.Read(c.Archive, c.NIP)
	if err != nil || len(found) > 0 {
		t.Fatal(err, found)
	}

	// January to April paid on their deadlines, May's ryczalt late, June's
	// ZUS early (June has no invoice yet), nothing for July
	var pays []payments.Payment
	pay := func(on, period, kind string, g int64) {
		pays = append(pays, payments.Payment{ID: on + kind, PaidOn: day(t, on), Period: day(t, period+"-01"), Kind: kind, Grosze: g})
	}

	dues := []string{"2026-02-20", "2026-03-20", "2026-04-20", "2026-05-20"}

	for i, due := range dues {
		period := fmt.Sprintf("2026-%02d", i+1)
		pay(due, period, "social", 45618)
		pay(due, period, "health", 49835)
		pay(due, period, "ryczalt", 160000)
	}

	pay("2026-06-22", "2026-05", "social", 45618)
	pay("2026-06-22", "2026-05", "health", 83058)
	pay("2026-06-25", "2026-05", "ryczalt", 160000)
	pay("2026-07-10", "2026-06", "social", 45618)
	pay("2026-07-10", "2026-06", "health", 83058)

	months, notes := tax.BuildYear(c, invs, pays, 2026, today, testPLN(t, c))
	if len(notes) > 0 {
		t.Fatal(notes)
	}

	out, err := os.CreateTemp(t.TempDir(), "status")
	if err != nil {
		t.Fatal(err)
	}

	r := newReport(out)
	v := tax.StatusOf(c, 2026, today, months)
	printStatus(r, v, nil)
	if err := r.flush(); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(out.Name())

	want := `ryczalt 2026
Mon 2026-07-20 | 12% ryczalt | preferential ZUS with chorobowa | rules official

Month    Invoice  Revenue PLN  Ryczalt*  Social  Health  Due             State
2026-01  INV-02     13 332.00     1 600  456.18  498.35  Fri 2026-02-20  [  OK  ]
2026-02  INV-03     13 332.00     1 600  456.18  498.35  Fri 2026-03-20  [  OK  ]
2026-03  INV-04     13 332.00     1 600  456.18  498.35  Mon 2026-04-20  [  OK  ]
2026-04  INV-05     13 332.00     1 599  456.18  498.35  Wed 2026-05-20  [  OK  ]
2026-05  INV-06     13 332.00     1 600  456.18  830.58  Mon 2026-06-22  [ WARN ] late, 2026-06-25
2026-06  -                  -       n/a  456.18  830.58  Mon 2026-07-20  [ FAIL ] no invoice; due by 2026-07-15
2026-07  -                  -       n/a  456.18  830.58  Thu 2026-08-20  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   66 660.00 PLN revenue, health bracket 60k-300k

Next payment  Thu 2026-08-20, for 2026-07
  zus             1 286.76  social 456.18, health 830.58
  ryczalt                   not yet invoiced
  total           1 286.76  PLN
  revenue              n/a  Jan-Jul, for the ZUS DRA (block XI, field 13)
`
	if string(b) != want {
		t.Errorf("got\n%s\nwant\n%s", b, want)
	}
	if !v.Failed {
		t.Error("a month without an invoice past the 15th must fail")
	}
}

// Suspended months have nothing due, so the hint to record payments starts
// at March, the first month with something to pay.
func TestStatusHintSkipsSuspended(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true,
		SuspendedFrom: day(t, "2026-01-01"), SuspendedUntil: day(t, "2026-02-01")}

	today := day(t, "2026-06-10")
	months, _ := tax.BuildYear(c, nil, nil, 2026, today, testPLN(t, c))

	r := newReport(nil)
	printStatus(r, tax.StatusOf(c, 2026, today, months), nil)
	if want := "ryczalt paid --on-due 2026-03..2026-04\n"; !strings.Contains(r.b.String(), want) {
		t.Errorf("want %q in:\n%s", want, r.b.String())
	}
}

// carryView returns the status view for the day today and whether it failed,
// as cmdStatus builds it.
func carryView(t *testing.T, c config.Config, files map[string]string, pays []payments.Payment, today string) (string, bool) {
	t.Helper()
	fakeNBPFlat(t)

	c.Archive, c.NIP, c.Rate, c.RevenueBasis = archivetest.WriteTree(t, files), archivetest.NIP, "12", "period_end"
	c.PreferentialUntil, c.Chorobowa = day(t, "2027-12-01"), true

	now := day(t, today)
	oldClock := clock
	clock = func() time.Time { return now.Add(12 * time.Hour) }
	t.Cleanup(func() { clock = oldClock })

	b := newBooks(c)
	b.pln = testPLN(t, c)
	if err := b.readInvoices(); err != nil {
		t.Fatal(err)
	}

	b.pays = pays
	v, _ := b.status(now.Year(), now)

	r := newReport(nil)
	printStatus(r, v, nil)

	return r.b.String(), v.Failed
}

func novDecFiles() map[string]string {
	return map[string]string{
		"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-12-01", "2026-11-30"),
		"2026-12/ksef-INV-12.xml": archivetest.FA("INV-12", "2027-01-01", "2026-12-31"),
	}
}

func paidMonth(t *testing.T, period string) []payments.Payment {
	on, p := day(t, "2026-12-15"), day(t, period+"-01")
	return []payments.Payment{
		{ID: period + "s", PaidOn: on, Period: p, Kind: "social", Grosze: 45618},
		{ID: period + "h", PaidOn: on, Period: p, Kind: "health", Grosze: 49835},
		{ID: period + "r", PaidOn: on, Period: p, Kind: "ryczalt", Grosze: 160000},
	}
}

func TestStatusCarriesLastYear(t *testing.T) {
	c := config.Config{BusinessStart: day(t, "2026-11-01")}
	pays := paidMonth(t, "2026-11")

	out, failed := carryView(t, c, novDecFiles(), pays, "2027-01-10")
	if !strings.Contains(out, "\n2026-12 ") || strings.Contains(out, "2026-11") {
		t.Errorf("want December in the table and November out of it:\n%s", out)
	}
	if !strings.Contains(out, "Next payment  Wed 2027-01-20, for 2026-12\n") || failed {
		t.Errorf("failed %v, want December as the next payment:\n%s", failed, out)
	}

	out, failed = carryView(t, c, novDecFiles(), pays, "2027-01-25")
	if !strings.Contains(out, "Overdue       Wed 2027-01-20, for 2026-12\n") || !failed {
		t.Errorf("failed %v, want December overdue:\n%s", failed, out)
	}

	out, failed = carryView(t, c, novDecFiles(), append(pays, paidMonth(t, "2026-12")...), "2027-01-25")
	if strings.Contains(out, "\n2026-1") || failed {
		t.Errorf("failed %v, want no 2026 row once December is paid:\n%s", failed, out)
	}
}

func TestStatusYearSoFarIsThisYear(t *testing.T) {
	files := novDecFiles()
	files["2027-01/ksef-INV-01.xml"] = archivetest.FA("INV-01", "2027-02-01", "2027-01-31")

	c := config.Config{BusinessStart: day(t, "2026-11-01")}
	out, _ := carryView(t, c, files, paidMonth(t, "2026-11"), "2027-02-05")

	if !strings.Contains(out, "\n2026-12 ") || !strings.Contains(out, "Year so far   13 332.00 PLN revenue, health bracket up to 60k\n") {
		t.Errorf("want December listed and 2027 revenue only in the year so far:\n%s", out)
	}
}

func TestStatusSettleLine(t *testing.T) {
	both := "[ INFO ] 2026 still to settle: PIT-28 between 2027-02-15 and 2027-04-30, health settlement by 2027-05-20 (ryczalt year)\n"
	health := "[ INFO ] 2026 still to settle: health settlement by 2027-05-20 (ryczalt year)\n"
	c := config.Config{BusinessStart: day(t, "2026-11-01")}

	cases := map[string]string{"2027-01-10": both, "2027-05-10": health, "2027-06-01": ""}

	for today, want := range cases {
		out, _ := carryView(t, c, novDecFiles(), nil, today)
		if want == "" && strings.Contains(out, "still to settle") || !strings.Contains(out, want) {
			t.Errorf("%s: want %q in:\n%s", today, want, out)
		}
	}

	c.SuspendedFrom = day(t, "2026-11-01")
	if out, _ := carryView(t, c, nil, nil, "2027-01-10"); strings.Contains(out, "still to settle") {
		t.Errorf("last year was suspended throughout:\n%s", out)
	}
}

// On the day a deadline falls, it has not passed: the payment is next and not
// overdue, the PIT-28 and the health settlement are still to do, and the
// month due that day is left out of the hint to record payments. 20 January
// 2027 is a Wednesday, 30 April 2027 a Friday, 20 May a Thursday; 20 March
// 2027 is a Saturday, so February is due on Monday the 22nd.
func TestStatusOnTheDeadline(t *testing.T) {
	c := config.Config{BusinessStart: day(t, "2026-11-01")}
	pays := paidMonth(t, "2026-11")

	out, failed := carryView(t, c, novDecFiles(), pays, "2027-01-20")
	if !strings.Contains(out, "Next payment  Wed 2027-01-20, for 2026-12\n") || failed {
		t.Errorf("failed %v, want December next and not overdue:\n%s", failed, out)
	}

	cases := map[string]string{
		"2027-04-30": "PIT-28 between 2027-02-15 and 2027-04-30, health settlement by 2027-05-20",
		"2027-05-01": "2026 still to settle: health settlement by 2027-05-20",
		"2027-05-20": "2026 still to settle: health settlement by 2027-05-20",
	}

	for today, want := range cases {
		if out, _ := carryView(t, c, novDecFiles(), nil, today); !strings.Contains(out, want) {
			t.Errorf("%s: want %q in:\n%s", today, want, out)
		}
	}

	if out, _ := carryView(t, c, novDecFiles(), nil, "2027-05-21"); strings.Contains(out, "still to settle") {
		t.Errorf("21 May: the settlement is overdue and no longer listed:\n%s", out)
	}

	if out, _ := carryView(t, c, nil, nil, "2027-03-22"); !strings.Contains(out, "ryczalt paid --on-due 2027-01\n") {
		t.Errorf("on the day February is due the hint stops at January:\n%s", out)
	}
	if out, _ := carryView(t, c, nil, nil, "2027-03-23"); !strings.Contains(out, "ryczalt paid --on-due 2027-01..2027-02\n") {
		t.Errorf("a day later it includes February:\n%s", out)
	}
}

// The hint to record payments speaks for this year's months. Carried months
// are last year's open ones, so they neither trigger it nor enter its range.
func TestStatusHintIsForThisYear(t *testing.T) {
	c := config.Config{BusinessStart: day(t, "2026-11-01")}

	// January: November and December are carried and overdue, nothing of 2027 is due yet
	out, _ := carryView(t, c, nil, nil, "2027-01-25")
	if !strings.Contains(out, "2026-12") || strings.Contains(out, "no payments recorded yet") {
		t.Errorf("carried months alone must not bring the hint:\n%s", out)
	}

	// March: January and February of 2027 are due and unpaid
	out, _ = carryView(t, c, nil, nil, "2027-03-25")
	if !strings.Contains(out, "ryczalt paid --on-due 2027-01..2027-02\n") {
		t.Errorf("want the hint for the months of 2027 only:\n%s", out)
	}
}

// With no previous year to settle, the view has no carried months and no settle line.
func TestStatusOutsideWindowUnchanged(t *testing.T) {
	c := config.Config{BusinessStart: day(t, "2026-10-01")}
	files := map[string]string{"2026-10/ksef-INV-10.xml": archivetest.FA("INV-10", "2026-11-01", "2026-10-31")}

	out, failed := carryView(t, c, files, nil, "2026-11-25")
	want := `ryczalt 2026
Wed 2026-11-25 | 12% ryczalt | preferential ZUS with chorobowa | rules official

Month    Invoice  Revenue PLN  Ryczalt*  Social  Health  Due             State
2026-10  INV-10     13 332.00     1 600  456.18  498.35  Fri 2026-11-20  [ FAIL ] zus, ryczalt
2026-11  -                  -       n/a  456.18  498.35  Mon 2026-12-21  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   13 332.00 PLN revenue, health bracket up to 60k

Overdue       Fri 2026-11-20, for 2026-10
  zus               954.53  social 456.18, health 498.35
  ryczalt         1 600.00  in full*
  total           2 554.53  PLN
  revenue        13 332.00  Jan-Oct, for the ZUS DRA (block XI, field 13)

[ INFO ] no payments recorded yet; if all were paid on time: ryczalt paid --on-due 2026-10
`
	if out != want || !failed {
		t.Errorf("failed %v:\n%s", failed, out)
	}
}

// A suspended month with an invoice owes ryczalt but no ZUS: the next
// payment has no zus row, not one that says "paid 0001-01-01".
func TestNextPaymentSuspendedMonthHasNoZus(t *testing.T) {
	fakeNBPFlat(t)
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-03-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true,
		SuspendedFrom: day(t, "2026-03-01"), SuspendedUntil: day(t, "2026-03-01")}
	mar := archive.Invoice{Number: "INV-03", Issued: day(t, "2026-04-01"), ServiceEnd: day(t, "2026-03-31"),
		Currency: "EUR", Total: money.Rat(333300)}
	today := day(t, "2026-04-10")

	months, _ := tax.BuildYear(c, []archive.Invoice{mar}, nil, 2026, today, testPLN(t, c))
	r := newReport(nil)
	printStatus(r, tax.StatusOf(c, 2026, today, months), nil)

	out := r.b.String()
	if !strings.Contains(out, "Next payment  Mon 2026-04-20, for 2026-03\n") ||
		!strings.Contains(out, "\n  ryczalt") || strings.Contains(out, "\n  zus") || strings.Contains(out, "0001-01-01") {
		t.Errorf("want ryczalt and no zus under the next payment:\n%s", out)
	}
}

// A return filed before 15 February counts as filed on it (art. 21 ust. 2
// pkt 2), so the window opens on the 15th even on a Sunday, as in 2026.
func TestStatusPITWindowStartsOnThe15th(t *testing.T) {
	c := config.Config{BusinessStart: day(t, "2025-11-01")}
	out, _ := carryView(t, c, nil, nil, "2026-01-10")

	want := "[ INFO ] 2025 still to settle: PIT-28 between 2026-02-15 and 2026-04-30, health settlement by 2026-05-20 (ryczalt year)\n"
	if !strings.Contains(out, want) {
		t.Errorf("want %q in:\n%s", want, out)
	}
}

// With an invoice that has no NBP rate the revenue is n/a, and so is the
// bracket that follows from it.
func TestStatusYearSoFarWithoutRate(t *testing.T) {
	fakeNBPDownFor(t, "2026-03-30")

	c := config.Config{BusinessStart: day(t, "2026-01-01"), Archive: archivetest.WriteTree(t, map[string]string{
		"2026-04/INV-03.xml": archivetest.FA("INV-03", "2026-04-01", "2026-03-31"),
	}), NIP: archivetest.NIP, Rate: "12", RevenueBasis: "period_end", PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}
	today := day(t, "2026-04-10")

	invs, _, err := archive.Read(c.Archive, c.NIP)
	if err != nil {
		t.Fatal(err)
	}

	months, _ := tax.BuildYear(c, invs, nil, 2026, today, testPLN(t, c))
	r := newReport(nil)
	printStatus(r, tax.StatusOf(c, 2026, today, months), nil)

	if want := "Year so far   n/a PLN revenue, health bracket n/a\n"; !strings.Contains(r.b.String(), want) {
		t.Errorf("want %q in:\n%s", want, r.b.String())
	}
}

// --year takes the same years as rules does, and an empty --today is refused.
func TestStatusFlagsAreChecked(t *testing.T) {
	years := []string{"-1", "20", "1999", "0", "", "2026-10", "abc"}

	for _, year := range years {
		_, err := run(t, cmdStatus, "--year", year)

		var exit exitError
		if want := "--year wants a year like 2026, got " + strconv.Quote(year); !errors.As(err, &exit) || exit.code != 2 || err.Error() != want {
			t.Errorf("--year %q: got %v, want %q", year, err, want)
		}
	}

	_, err := run(t, cmdStatus, "--today", "")

	var exit exitError
	if want := `--today wants a date like 2026-11-20, got ""`; !errors.As(err, &exit) || exit.code != 2 || err.Error() != want {
		t.Errorf("empty --today: got %v, want %q", err, want)
	}
}

// A year before the business started has no months, but the warnings about the archive
// still show: they do not depend on the months.
func TestStatusWithoutMonthsShowsArchiveWarnings(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{"2026-03/INV-02.xml": "not an invoice"})
	cfg := writeConfig(t, root, "business_start=2025-06", "business_start=2027-01", "ulga_until=2025-12", "ulga_until=")

	out, err := run(t, cmdStatus, "-c", cfg, "--today", "2026-11-20", "--year", "2026")
	if !strings.Contains(out, "No months of business in 2026 up to today.\n") ||
		!strings.Contains(out, "[ WARN ]") || !strings.Contains(out, "INV-02.xml") {
		t.Errorf("want the empty year and the warning about INV-02.xml:\n%s", out)
	}

	if err != nil {
		t.Errorf("status fails only on a month that failed, got %v", err)
	}
}

// An FP/FS that the rules do not know is shown as n/a, as the social and health next to
// it are, and not left out as if none were due.
func TestStatusNextPaymentShowsUnknownFPFS(t *testing.T) {
	today := day(t, "2030-03-10")
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2030-01-01"),
		PreferentialUntil: day(t, "2031-12-01"), Chorobowa: true}
	months, _ := tax.BuildYear(c, nil, nil, 2030, today, testPLN(t, c))

	r := newReport(nil)
	printStatus(r, tax.StatusOf(c, 2030, today, months), nil)

	if want := "social n/a, health n/a, FP/FS n/a\n"; !strings.Contains(r.b.String(), want) {
		t.Errorf("want %q in:\n%s", want, r.b.String())
	}
}

// The revenue row names the months it adds up, and is left out for a month
// of an earlier year.
func TestNextPaymentRevenueRow(t *testing.T) {
	c := config.Config{Rate: "12", RevenueBasis: "period_end", BusinessStart: day(t, "2026-01-01"),
		PreferentialUntil: day(t, "2027-12-01"), Chorobowa: true}

	cases := []struct {
		name  string
		year  int
		today string
		want  string
	}{
		{"January", 2026, "2026-01-10", "  revenue              n/a  Jan, for the ZUS DRA (block XI, field 13)\n"},
		{"a carried month of last year", 2027, "2027-01-10", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			today := day(t, tc.today)
			months, _ := tax.BuildYear(c, nil, nil, 2026, today, testPLN(t, c))

			r := newReport(nil)
			printStatus(r, tax.StatusOf(c, tc.year, today, months), nil)

			got := r.b.String()
			if tc.want == "" && strings.Contains(got, "revenue  ") {
				t.Errorf("want no revenue row in:\n%s", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("want %q in:\n%s", tc.want, got)
			}
		})
	}
}
