package register

import (
	"bytes"
	"encoding/csv"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// testRows builds the rows of 2026 from four invoices: two in PLN without a
// buyer id, one in PLN for a German buyer with a VAT number, and one in euros
// at a fixed rate for a German buyer with a company id.
func testRows(t *testing.T) (config.Config, []Row) {
	t.Helper()
	day := func(s string) time.Time { return dayOf(t, s) }

	c := config.Config{
		NIP:           "5260250274",
		Rate:          "12",
		RevenueBasis:  "period_end",
		BusinessStart: day("2026-01-01"),
		JPK:           config.JPK{FirstName: "Jan", Surname: "Testowy", BirthDate: "1990-01-01", TaxOffice: "1471", Email: "jan@example.com"},
	}

	invs := []archive.Invoice{
		{Number: "INV-03", Issued: day("2026-03-02"), ServiceEnd: day("2026-02-28"), Currency: "PLN", Total: big.NewRat(1000, 1)},
		{
			Number: "INV-04", Issued: day("2026-04-01"), ServiceEnd: day("2026-03-31"), Currency: "EUR", Total: big.NewRat(3333, 1),
			KSeFNumber: "5260250274-20260401-ABCDEF123456-AB", BuyerCode: "DE", BuyerID: "HRB 12345",
		},
		{
			Number: "INV-05", Issued: day("2026-05-02"), ServiceEnd: day("2026-04-30"), Currency: "PLN", Total: big.NewRat(2000, 1),
			BuyerCode: "DE", BuyerID: "123456789", BuyerVAT: true,
		},
		{Number: "INV-A&B", Issued: day("2026-06-02"), ServiceEnd: day("2026-05-31"), Currency: "PLN", Total: big.NewRat(500, 1)},
	}

	pln := func(inv archive.Invoice) (int64, nbp.Rate, error) {
		if inv.Currency == "PLN" {
			return inv.Total.Num().Int64() * 100, nbp.Rate{}, nil
		}

		return 1333200, nbp.Rate{Mid: "4.0000", Table: "062/A/NBP/2026", Date: "2026-03-30"}, nil
	}

	rows, notes, unrated := Rows(c, invs, 2026, pln)
	if len(notes) > 0 || len(unrated) > 0 {
		t.Fatalf("notes %v, unrated %v", notes, unrated)
	}

	return c, rows
}

// The file is validated against the official schema in testdata/jpk_ewp4 when
// xmllint is installed.
func TestJPKSchema(t *testing.T) {
	c, rows := testRows(t)
	created := time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)

	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed; schema not checked")
	}

	cases := map[string]int{"first file": 1, "correction": 2}

	for name, purpose := range cases {
		out, err := JPK(c, rows, 2026, purpose, created)
		if err != nil {
			t.Fatal(err)
		}

		f := filepath.Join(t.TempDir(), "jpk.xml")
		if err := os.WriteFile(f, out, 0o600); err != nil {
			t.Fatal(err)
		}

		schema := filepath.Join("testdata", "jpk_ewp4", "Schemat_JPK_EWP(4)_v1-0.xsd")
		if b, err := exec.Command("xmllint", "--noout", "--nonet", "--schema", schema, f).CombinedOutput(); err != nil {
			t.Errorf("%s: JPK_EWP does not validate:\n%s\n%s", name, b, out)
		}
	}
}

func TestJPKContent(t *testing.T) {
	c, rows := testRows(t)
	b, err := JPK(c, rows, 2026, 2, time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	out := string(b)
	cases := []string{
		"<CelZlozenia>2</CelZlozenia>",
		"<DataWytworzeniaJPK>2027-02-01T12:00:00Z</DataWytworzeniaJPK>",
		"<K_5>5260250274-20260401-ABCDEF123456-AB</K_5>",
		"<K_6>DE</K_6>\n    <K_7>HRB 12345</K_7>",
		"<K_4>INV-A&amp;B</K_4>",
		"<LiczbaWierszy>4</LiczbaWierszy>",
		"<SumaPrzychodow>16832.00</SumaPrzychodow>",
		"<etd:NIP>5260250274</etd:NIP>",
	}

	for _, want := range cases {
		if !strings.Contains(out, want) {
			t.Errorf("JPK lacks %q:\n%s", want, out)
		}
	}
}

// JPK refuses a file the schema would reject.
func TestJPKRefuses(t *testing.T) {
	c, rows := testRows(t)
	created := time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)

	noOffice := c
	noOffice.JPK.TaxOffice = ""

	badRate := slices.Clone(rows)
	badRate[0].Rate = "7"

	cases := []struct {
		name    string
		c       config.Config
		rows    []Row
		purpose int
		want    string
	}{
		{"no rows", c, nil, 1, "the register has no rows"},
		{"no tax office", noOffice, rows, 1, "needs tax_office in the config"},
		{"a rate not in the act", c, badRate, 1, `INV-03: "7" is not a ryczałt rate`},
		{"purpose", c, rows, 7, "CelZlozenia 7 is not 1 or 2"},
	}

	for _, tc := range cases {
		if _, err := JPK(tc.c, tc.rows, 2026, tc.purpose, created); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
}

// The CSV has a column for every ryczałt rate, the amount under its rate and
// under Ogółem, and a quoted note when it holds a comma.
func TestCSV(t *testing.T) {
	_, rows := testRows(t)

	b, err := CSV(rows)
	if err != nil {
		t.Fatal(err)
	}

	recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if len(recs) != 1+len(rows) || len(recs[0]) != 6+len(rules.RyczaltRates)+2 {
		t.Fatalf("got %d records of %d fields", len(recs), len(recs[0]))
	}

	head := recs[0]
	col := slices.Index(head, "12%")
	euro := recs[2]
	if euro[col] != "13332.00" || euro[len(euro)-2] != "13332.00" || head[len(head)-2] != "Ogółem" {
		t.Errorf("header %q, row %q", head, euro)
	}

	if note := euro[len(euro)-1]; !strings.HasPrefix(note, "EUR 3333.00 x 4.0000, NBP 062/A/NBP/2026") {
		t.Errorf("note %q", note)
	}
}
