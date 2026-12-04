package main

import (
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
)

func ewidArchive(t *testing.T) (cfg, root string) {
	t.Helper()
	fakeNBPFlat(t)
	oldClock := clock // 1 February 2027: the NBP table of 30 December 2026, which INV-12 needs, is out
	clock = func() time.Time { return time.Date(2027, 2, 1, 12, 0, 0, 0, calendar.Warsaw) }
	t.Cleanup(func() { clock = oldClock })
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	vatBuyer := strings.Replace(archivetest.FA("INV-05", "2026-05-02", "2026-04-30"), "<Fa>",
		"<Podmiot2><DaneIdentyfikacyjne><KodUE>DE</KodUE><NrVatUE>123456789</NrVatUE><Nazwa>Client GmbH</Nazwa></DaneIdentyfikacyjne></Podmiot2><Fa>", 1)
	idBuyer := strings.Replace(archivetest.FA("INV-04", "2026-04-01", "2026-03-31"), "<Fa>",
		"<Podmiot2><DaneIdentyfikacyjne><KodKraju>DE</KodKraju><NrID>HRB 12345</NrID><Nazwa>Client GmbH</Nazwa></DaneIdentyfikacyjne></Podmiot2><Fa>", 1)

	root = archivetest.WriteTree(t, map[string]string{
		"2026-04/ksef-INV-04.xml":     idBuyer,
		"2026-04/ksef-INV-04.upo.xml": archivetest.UPO([2]string{"INV-04", "5260250274-20260401-ABCDEF123456-AB"}),
		"2026-05/INV-05.xml":          vatBuyer,
		"2026-03/invoice.json":        archivetest.Invoify("INV-03", "2026-03-02T00:00:00.000Z"),
		"2027-01/INV-12.xml":          archivetest.FA("INV-12", "2027-01-04", "2026-12-31"), // issued in 2027, revenue dated in 2026
	})

	cfg = writeConfig(t, root, "[jpk]\nfirst_name=Jan\nsurname=Testowy\nbirth_date=1990-01-01\ntax_office=1471\n")

	return cfg, root
}

func TestEwidCSV(t *testing.T) {
	cfg, _ := ewidArchive(t)
	out, err := run(t, cmdEwid, "-c", cfg, "--csv", "2026")
	if err != nil {
		t.Fatal(err)
	}

	recs, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 5 || len(recs[0]) != 17 || recs[0][10] != "12%" || recs[0][15] != "Ogółem" {
		t.Fatalf("want a header and 4 rows of 17 columns:\n%s", out)
	}

	want := [][]string{
		{"1", "2026-03-02", "2026-02-28", "", "INV-03", "", "13332.00"},
		{"2", "2026-04-01", "2026-03-31", "5260250274-20260401-ABCDEF123456-AB", "INV-04", "DE HRB 12345", "13332.00"},
		{"3", "2026-05-02", "2026-04-30", "", "INV-05", "DE123456789", "13332.00"},
		{"4", "2027-01-04", "2026-12-31", "", "INV-12", "", "13332.00"},
	}

	for i, w := range want {
		r := recs[i+1]
		got := []string{r[0], r[1], r[2], r[3], r[4], r[5], r[10]}
		if strings.Join(got, "|") != strings.Join(w, "|") || r[15] != r[10] || r[6] != "" {
			t.Errorf("row %d: got %q", i+1, r)
		}
	}

	if !strings.HasPrefix(recs[1][16], "EUR 3333.00 x 4") {
		t.Errorf("note: %q", recs[1][16])
	}
}

func TestEwidJPK(t *testing.T) {
	cfg, _ := ewidArchive(t)
	out, err := run(t, cmdEwid, "-c", cfg, "--jpk", "2026")
	if err != nil {
		t.Fatal(err)
	}

	cases := []string{"<CelZlozenia>1</CelZlozenia>", "<K_5>5260250274-20260401-ABCDEF123456-AB</K_5>",
		"<K_6>DE</K_6>\n    <K_7>HRB 12345</K_7>", "<K_7>123456789</K_7>", "<LiczbaWierszy>4</LiczbaWierszy>",
		"<SumaPrzychodow>53328.00</SumaPrzychodow>", "<etd:NIP>5260250274</etd:NIP>"}

	for _, want := range cases {
		if !strings.Contains(out, want) {
			t.Errorf("JPK lacks %q", want)
		}
	}

	if fixed, _ := run(t, cmdEwid, "-c", cfg, "--jpk", "--correction", "2026"); !strings.Contains(fixed, "<CelZlozenia>2</CelZlozenia>") {
		t.Error("--correction must give CelZlozenia 2")
	}
}

func TestEwidRefusals(t *testing.T) {
	cfg, root := ewidArchive(t)
	noJPK := writeConfig(t, root)

	var exit exitError
	if _, err := run(t, cmdEwid, "-c", noJPK, "--jpk", "2026"); !errors.As(err, &exit) || exit.code != 2 ||
		!strings.Contains(err.Error(), "birth_date, first_name, surname, tax_office") {
		t.Errorf("--jpk without [jpk]: %v", err)
	}

	cases := [][]string{{"--csv", "--jpk"}, {"--correction"}, {"26"}}

	for _, args := range cases {
		if _, err := run(t, cmdEwid, append([]string{"-c", cfg}, args...)...); !errors.As(err, &exit) || exit.code != 2 {
			t.Errorf("%v: want exit 2, got %v", args, err)
		}
	}

	if out, _ := run(t, cmdEwid, "-c", cfg, "2025"); !strings.Contains(out, "No revenue in the year") {
		t.Errorf("empty year: %s", out)
	}
}

// Without colours nothing is painted yellow, so the flagged cells carry a
// star and the legend starts with it.
func TestEwidLegendWithoutColour(t *testing.T) {
	cfg, _ := ewidArchive(t)
	out, err := run(t, cmdEwid, "-c", cfg, "2026")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "yellow") || !strings.Contains(out, "\n*: ") || !strings.Contains(out, "DE HRB 12345*") {
		t.Errorf("want starred cells and a legend starting with *:\n%s", out)
	}
}

// An entry made after the 20th of the month after its revenue is marked and
// explained. March's revenue is due in by Monday 20 April 2026: an invoice
// issued that day is in time, one issued on the 21st is late.
func TestEwidMarksLateEntries(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{
		"2026-04/INV-A.xml": archivetest.FA("INV-A", "2026-04-20", "2026-03-31"),
		"2026-04/INV-B.xml": archivetest.FA("INV-B", "2026-04-21", "2026-03-31"),
	})
	cfg := writeConfig(t, root)

	out, err := run(t, cmdEwid, "-c", cfg, "2026")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "2026-04-21*") || strings.Contains(out, "2026-04-20*") ||
		!strings.Contains(out, "*: entered after the 20th of the next month (par. 6)") {
		t.Errorf("want only the entry of the 21st marked, and the legend:\n%s", out)
	}
}

// An invoice with revenue before the business started is listed, and the
// register says what ryczalt year says about it.
func TestEwidNotesAnInvoiceBeforeTheBusinessStarted(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{
		"2025-04/INV-00.xml": archivetest.FA("INV-00", "2025-04-02", "2025-03-31"),
		"2025-07/INV-06.xml": archivetest.FA("INV-06", "2025-07-02", "2025-06-30"),
	})
	cfg := writeConfig(t, root) // business_start=2025-06

	out, err := run(t, cmdEwid, "-c", cfg, "2025")
	if err != nil {
		t.Fatal(err)
	}

	lines := []string{
		"2 entries",
		"INV-00",
		"INV-00: revenue on 2025-03-31, before tax.business_start; not counted",
	}

	for _, want := range lines {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in:\n%s", want, out)
		}
	}
}
