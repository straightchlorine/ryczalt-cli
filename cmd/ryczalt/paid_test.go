package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// writeFromJanuary writes a config for root whose business starts in
// January 2026, with no ulga na start.
func writeFromJanuary(t *testing.T, root string) string {
	t.Helper()

	return writeConfig(t, root, "business_start=2025-06", "business_start=2026-01", "ulga_until=2025-12", "ulga_until=")
}

func TestParsePaidArgs(t *testing.T) {
	today := day(t, "2026-11-25")
	cases := []struct {
		name   string
		args   []string
		on     string
		onDue  bool
		want   tax.PaidRequest
		errHas string
	}{
		{
			name: "one month, the default kinds, today",
			args: []string{"2026-10"},
			want: tax.PaidRequest{First: day(t, "2026-10-01"), Last: day(t, "2026-10-01"), Override: -1, PaidOn: today},
		},
		{
			name: "a range with a kind",
			args: []string{"2026-01..2026-03", "zus"},
			on:   "2026-02-18",
			want: tax.PaidRequest{
				First: day(t, "2026-01-01"), Last: day(t, "2026-03-01"), Kind: "zus", Override: -1,
				PaidOn: day(t, "2026-02-18"),
			},
		},
		{
			name: "an amount for one month and one kind",
			args: []string{"2026-10", "health", "830,58"},
			want: tax.PaidRequest{
				First: day(t, "2026-10-01"), Last: day(t, "2026-10-01"), Kind: "health", Override: 83058,
				PaidOn: today,
			},
		},
		{
			name:  "on the deadline",
			args:  []string{"2026-10"},
			onDue: true,
			want:  tax.PaidRequest{First: day(t, "2026-10-01"), Last: day(t, "2026-10-01"), Override: -1, PaidOn: today, OnDue: true},
		},
		{name: "no argument", errHas: "usage: ryczalt paid"},
		{name: "four arguments", args: []string{"2026-10", "zus", "1", "2"}, errHas: "usage: ryczalt paid"},
		{name: "--on with --on-due", args: []string{"2026-10"}, on: "2026-11-01", onDue: true, errHas: "usage: ryczalt paid"},
		{name: "not a period", args: []string{"october"}, errHas: `period "october" is not a month`},
		{name: "a range backwards", args: []string{"2026-03..2026-01"}, errHas: "a range must run forward"},
		{name: "a range over a year end", args: []string{"2026-11..2027-01"}, errHas: "within one year"},
		{name: "an unknown kind", args: []string{"2026-10", "vat"}, errHas: `kind "vat" is not one of social, health, fpfs, ryczalt, zus`},
		{name: "a month 13", args: []string{"2026-13"}, errHas: `month "2026-13" is not like 2026-11`},
		{name: "a month 00", args: []string{"2026-00"}, errHas: `month "2026-00" is not like 2026-11`},
		{name: "a range to month 13", args: []string{"2026-01..2026-13"}, errHas: `month "2026-13" is not like 2026-11`},
		{name: "an amount for zus", args: []string{"2026-10", "zus", "100"}, errHas: "needs one month and one kind"},
		{name: "an amount for a range", args: []string{"2026-09..2026-10", "social", "100"}, errHas: "needs one month and one kind"},
		{name: "an amount that is no amount", args: []string{"2026-10", "social", "0"}, errHas: `amount "0" is not like`},
		{name: "a date that is no date", args: []string{"2026-10"}, on: "yesterday", errHas: "--on wants a date"},
		{name: "a date in the future", args: []string{"2026-10"}, on: "2026-11-26", errHas: "--on 2026-11-26 is in the future"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parsePaidArgs(c.args, c.on, c.onDue, today)
			if c.errHas != "" {
				var exit exitError
				if !errors.As(err, &exit) || exit.code != 2 || !strings.Contains(err.Error(), c.errHas) {
					t.Fatalf("got %v, want a usage error with %q", err, c.errHas)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPaymentTable(t *testing.T) {
	pay := func(id, on, period, kind string, g int64) payments.Payment {
		return payments.Payment{ID: id, PaidOn: day(t, on), Period: day(t, period+"-01"), Kind: kind, Grosze: g}
	}
	ps := []payments.Payment{
		pay("b", "2026-11-20", "2026-10", "health", 83058),
		pay("a", "2026-11-18", "2026-10", "social", 42086),
		pay("old", "2025-12-20", "2025-11", "social", 100),
	}
	twin := []payments.Payment{pay("c", "2026-11-20", "2026-10", "health", 83058)}

	got := paymentTable(ps, twin, 2026)
	want := [][]string{
		{"Id", "Paid on", "For", "Kind", "PLN"},
		{"a", "2026-11-18", "2026-10", "social", "420.86"},
		{"b", "2026-11-20", "2026-10", "health", "830.58"},
		{"c", "2026-11-20", "2026-10", "health (not counted)", "830.58"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	if got := paymentTable(ps, nil, 2024); len(got) != 1 {
		t.Errorf("a year with no payment: %v", got)
	}
}

// A payments file that cannot be read may hold what is about to be recorded:
// paid refuses and names it, and writes nothing.
func TestPaidRefusesWithAnUnreadableFile(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{
		"2026-02/INV-01.xml":    archivetest.FA("INV-01", "2026-02-01", "2026-01-31"),
		"2026/payments.box.csv": "id,date\n",
	})
	cfg := writeFromJanuary(t, root)

	_, err := run(t, cmdPaid, "-c", cfg, "2026-01", "zus", "--on", "2026-02-18")
	if err == nil || !strings.Contains(err.Error(), "2026/payments.box.csv") {
		t.Errorf("want a refusal naming the file, got %v", err)
	}

	if files, _ := filepath.Glob(filepath.Join(root, "2026", "payments.*.csv")); len(files) != 1 {
		t.Errorf("paid wrote a file: %v", files)
	}

	if _, err := run(t, cmdPaid, "-c", cfg, "--list", "2026"); err != nil {
		t.Errorf("--list reads only: %v", err)
	}
}

// void appends to the same file paid does, so it refuses the same way.
func TestVoidRefusesWithAnUnreadableFile(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026/payments.box.csv": "id,date\n",
	})
	cfg := writeConfig(t, root)

	_, err := run(t, cmdVoid, "-c", cfg, "a1")
	if err == nil || !strings.Contains(err.Error(), "2026/payments.box.csv") {
		t.Errorf("want a refusal naming the file, got %v", err)
	}

	if files, _ := filepath.Glob(filepath.Join(root, "2026", "payments.*.csv")); len(files) != 1 {
		t.Errorf("void wrote a file: %v", files)
	}
}

// --on-due records a payment as made, so a deadline still ahead is refused
// as --on is. The deadline of the current month falls in the next month.
func TestPaidOnDueRefusesTheFuture(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, nil)
	cfg := writeConfig(t, root)

	oldClock := clock
	clock = func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })

	var exit exitError
	_, err := run(t, cmdPaid, "-c", cfg, "--on-due", "2026-11")
	if !errors.As(err, &exit) || exit.code != 2 || !strings.Contains(err.Error(), "still ahead") {
		t.Errorf("want a usage error about the deadline, got %v", err)
	}

	if files, _ := filepath.Glob(filepath.Join(root, "*", "payments.*.csv")); len(files) != 0 {
		t.Errorf("paid wrote a file: %v", files)
	}
}

// Of one transfer recorded on two machines one row is left out; void takes
// either id, paid --list shows both, and what is left counts once without a warning.
func TestVoidEitherRowOfOneTransfer(t *testing.T) {
	const head = "id,paid_on,period,kind,amount,note" + "\n"
	files := map[string]string{
		"2026/payments.box.csv":    head + "a1,2026-11-18,2026-10,social,420.86,\n",
		"2026/payments.laptop.csv": head + "a2,2026-11-18,2026-10,social,420.86,\n",
	}

	cases := []string{"a1", "a2"}

	for _, id := range cases {
		root := archivetest.WriteTree(t, files)
		cfg := writeConfig(t, root)

		out, err := run(t, cmdPaid, "-c", cfg, "--list", "2026")
		if err != nil || !strings.Contains(out, "a1 ") || !strings.Contains(out, "a2 ") ||
			strings.Count(out, "(not counted)") != 1 || !strings.Contains(out, "void a1 or ryczalt void a2") {
			t.Errorf("list: %v\n%s", err, out)
		}

		if _, err := run(t, cmdVoid, "-c", cfg, id); err != nil {
			t.Fatalf("void %s: %v", id, err)
		}

		l, err := payments.Load(root)
		if err != nil || len(l.Payments) != 1 || len(l.Warnings) != 0 || l.Payments[0].ID == id {
			t.Errorf("after void %s: %v, %q, %v", id, l.Payments, l.Warnings, err)
		}
	}
}

// Wrong arguments are a usage error whatever state the payments files are in.
func TestPaidUsageBeforeUnreadableFile(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026/payments.box.csv": "id,date\n"})
	cfg := writeConfig(t, root)

	cases := [][]string{{}, {"nonsense"}, {"2026-10", "nonsense"}, {"2026-10", "social", "x"}, {"--on", "x", "2026-10"}}

	for _, args := range cases {
		var exit exitError
		_, err := run(t, cmdPaid, append([]string{"-c", cfg}, args...)...)
		if !errors.As(err, &exit) || exit.code != 2 {
			t.Errorf("paid %v: want exit 2, got %v", args, err)
		}
	}
}

// A run that records several rows and cannot write them records none, and
// reports none as recorded.
func TestPaidWritesAllRowsOrNone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}

	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{
		"2026-02/INV-01.xml": archivetest.FA("INV-01", "2026-02-01", "2026-01-31"),
	})
	locked := filepath.Join(root, "2026")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	cfg := writeFromJanuary(t, root)

	out, err := run(t, cmdPaid, "-c", cfg, "2026-01", "zus", "--on", "2026-02-18")
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("want the append to fail with permission denied, got %v\n%s", err, out)
	}

	if files, _ := filepath.Glob(filepath.Join(root, "*", "payments.*.csv")); len(files) != 0 {
		t.Errorf("rows were written although the run failed: %v", files)
	}

	if strings.Contains(out, "[  OK  ]") {
		t.Errorf("a payment was reported as recorded:\n%s", out)
	}
}

// A run that crosses New Year records each row in the file of the year it was
// paid in, and says so in the order of the years.
func TestPaidAcrossNewYear(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	oldClock := clock
	clock = func() time.Time { return time.Date(2027, 2, 1, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })

	root := archivetest.WriteTree(t, nil)
	cfg := writeFromJanuary(t, root)

	// The deadline is the 20th of the next month, moved to a working day.
	// 20 December 2026 is a Sunday, so November is due on Monday the 21st.
	// 20 January 2027 is a Wednesday, so December is due that day.
	out, err := run(t, cmdPaid, "-c", cfg, "--on-due", "2026-11..2026-12", "social")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	cases := map[string]string{"2026": "2026-12-21,2026-11,social", "2027": "2027-01-20,2026-12,social"}

	for year, want := range cases {
		files, _ := filepath.Glob(filepath.Join(root, year, "payments.*.csv"))
		if len(files) != 1 {
			t.Fatalf("%s: files %v", year, files)
		}

		l, err := payments.Load(root)
		if err != nil {
			t.Fatal(err)
		}

		ps := l.Payments

		b, _ := os.ReadFile(files[0])
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) != 2 || !strings.Contains(lines[1], want) || len(ps) != 2 {
			t.Errorf("%s holds %q, want one row with %s", year, lines, want)
		}
	}

	i26 := strings.Index(out, filepath.Join(root, "2026", "payments."))
	i27 := strings.Index(out, filepath.Join(root, "2027", "payments."))
	if i26 < 0 || i27 < i26 {
		t.Errorf("the lines should name the 2026 file, then the 2027 file:\n%s", out)
	}
}

// An id given twice is voided once.
func TestVoidAnIdGivenTwice(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026/payments.box.csv": "id,paid_on,period,kind,amount,note\na1,2026-11-18,2026-10,social,420.86,\n",
	})
	cfg := writeConfig(t, root)

	out, err := run(t, cmdVoid, "-c", cfg, "a1", "a1")
	if err != nil || strings.Count(out, "voided a1") != 1 {
		t.Errorf("%v\n%s", err, out)
	}

	files, _ := filepath.Glob(filepath.Join(root, "2026", "payments.*.csv"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if strings.Contains(f, "box") {
			continue
		}

		if n := strings.Count(string(b), ",void,"); n != 1 {
			t.Errorf("%s has %d void rows:\n%s", f, n, b)
		}
	}
}

// paid checks its arguments before it looks for a config or a ledger, so
// wrong ones are a usage error even where there is no config.
func TestPaidChecksArgumentsBeforeTheConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("RYCZALT_CONFIG", "")

	cases := [][]string{{"nonsense"}, {"2026-10", "nonsense"}, {"--on", "2026-10-01", "--on-due", "2026-10"}}

	for _, args := range cases {
		var exit exitError
		_, err := run(t, cmdPaid, args...)
		if !errors.As(err, &exit) || exit.code != 2 || strings.Contains(err.Error(), "ryczalt.conf.example") {
			t.Errorf("paid %v: want a usage error about the arguments, got %v", args, err)
		}
	}
}

// --list records nothing, so --on and --on-due have no meaning with it.
func TestPaidListRefusesOnAndOnDue(t *testing.T) {
	cfg := writeConfig(t, archivetest.WriteTree(t, nil))

	cases := [][]string{{"--on", "2026-10-01"}, {"--on-due"}, {"--on", ""}}

	for _, extra := range cases {
		var exit exitError
		_, err := run(t, cmdPaid, append([]string{"-c", cfg, "--list"}, extra...)...)
		if !errors.As(err, &exit) || exit.code != 2 || !strings.Contains(err.Error(), "takes neither --on nor --on-due") {
			t.Errorf("paid --list %v: want a usage error, got %v", extra, err)
		}
	}
}
