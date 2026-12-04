package archive

import (
	"os"
	"strings"
	"testing"
)

// The buyer of a draft reads as the buyer of the FA(3) that ksef-cli converts
// from it, for every custom field it takes.
func TestReadDraftBuyer(t *testing.T) {
	type field = customInput

	cases := []struct {
		name    string
		country string
		fields  []field
		code    string
		id      string
		vat     bool
		noID    string
	}{
		{"NrVatUE", "Germany", []field{{"NrVatUE", "DE 123456789"}}, "DE", "123456789", true, ""},
		{"VAT UE", "", []field{{"VAT UE", "DE123456789"}}, "DE", "123456789", true, ""},
		{"VAT-UE", "", []field{{"VAT-UE", "de123456789"}}, "DE", "123456789", true, ""},
		{"VAT ID, any case", "", []field{{" vat id ", "FR12345678901"}}, "FR", "12345678901", true, ""},
		{"VAT", "", []field{{"VAT", "NL123456789B01"}}, "NL", "123456789B01", true, ""},
		{"Greek VAT number", "Greece", []field{{"VAT", "EL123456789"}}, "GR", "123456789", true, ""},
		{"Greek VAT number typed with GR", "Greece", []field{{"VAT", "GR123456789"}}, "GR", "123456789", true, ""},
		{"Greek VAT number typed with gr, no country", "", []field{{"NrVatUE", "gr 123456789"}}, "GR", "123456789", true, ""},
		{"NIP", "", []field{{"NIP", "526-025-02-74"}}, "PL", "5260250274", true, ""},
		{"NIP with prefix", "", []field{{"NIP", "PL 5260250274"}}, "PL", "5260250274", true, ""},
		{"Polish VAT number", "", []field{{"VAT", "PL5260250274"}}, "PL", "5260250274", true, ""},
		{"NrID with KodKraju", "", []field{{"NrID", "HRB 12345"}, {"KodKraju", "de"}}, "DE", "HRB 12345", false, ""},
		{"NrID with the country name", "Germany", []field{{"NrID", "HRB 12345"}}, "DE", "HRB 12345", false, ""},
		{"VAT number of a state outside the EU", "United States", []field{{"VAT", "US123456789"}}, "US", "US123456789", false, ""},
		{"that, with no country", "", []field{{"VAT ID", "CH123456"}}, "CH", "CH123456", false, ""},
		{"NrVatUE before VAT", "", []field{{"VAT", "FR12345678901"}, {"NrVatUE", "DE123456789"}}, "DE", "123456789", true, ""},
		{"NIP before VAT", "", []field{{"VAT", "DE123456789"}, {"NIP", "5260250274"}}, "PL", "5260250274", true, ""},
		{"VAT before NrID", "", []field{{"NrID", "HRB 12345"}, {"VAT", "DE123456789"}}, "DE", "123456789", true, ""},
		{"an empty field hides the next key", "Germany", []field{{"NrVatUE", ""}, {"VAT", "DE123456789"}}, "", "", false, "DE"},
		{"no id, the country by name", "Germany", nil, "", "", false, "DE"},
		{"no id, the country unknown", "Atlantis", []field{{"Phone", "1"}}, "", "", false, ""},
	}

	for _, c := range cases {
		b := draftJSON(t, draftSpec{number: "INV-1", date: "2026-12-01", country: c.country, fields: c.fields})

		inv, _, err := ReadDraft(b)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if inv.BuyerCode != c.code || inv.BuyerID != c.id || inv.BuyerVAT != c.vat || inv.noBuyerID != c.noID {
			t.Errorf("%s: got %q %q %v %q, want %q %q %v %q", c.name,
				inv.BuyerCode, inv.BuyerID, inv.BuyerVAT, inv.noBuyerID, c.code, c.id, c.vat, c.noID)
		}
	}
}

func TestCountryCode(t *testing.T) {
	cases := []struct{ in, want string }{
		{"EL", "GR"}, {"el", "GR"}, {"GR", "GR"}, {"XX", ""}, {"ZZ", ""}, {"PL", "PL"},
		{" de ", "DE"}, {"Greece", "GR"}, {"Niemcy", "DE"}, {"", ""}, {"POL", ""},
	}

	for _, c := range cases {
		if got := countryCode(c.in); got != c.want {
			t.Errorf("countryCode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A buyer with no id keeps its country, written as an ISO code.
func TestSetBuyerCountry(t *testing.T) {
	cases := []struct{ country, want string }{
		{"EL", "GR"},
		{"XX", ""},
	}

	for _, c := range cases {
		var inv Invoice
		inv.setBuyer(c.country, nil)
		if inv.noBuyerID != c.want {
			t.Errorf("a buyer in %s reads as %q, want %q", c.country, inv.noBuyerID, c.want)
		}
	}
}

// buyerCase is one row of testdata/buyer-cases.tsv, the file ksef-cli tests its
// own buyer rules with.
type buyerCase struct {
	name, country string
	fields        []customInput
	kind          string // nip, vat, other, none or refused
	code, id      string
}

// readBuyerCases reads the shared fixture. Lines that start with # are comments
// and the first other line names the columns.
func readBuyerCases(t *testing.T) []buyerCase {
	t.Helper()

	b, err := os.ReadFile("testdata/buyer-cases.tsv")
	if err != nil {
		t.Fatal(err)
	}

	var cases []buyerCase
	header := true
	for line := range strings.Lines(string(b)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if header {
			header = false
			continue
		}

		col := strings.Split(line, "\t")
		if len(col) != 6 {
			t.Fatalf("buyer-cases.tsv: want 6 columns, got %d in %q", len(col), line)
		}

		c := buyerCase{name: col[0], country: col[1], kind: col[3], code: col[4], id: col[5]}
		for pair := range strings.SplitSeq(col[2], ";") {
			if key, value, ok := strings.Cut(pair, "="); ok {
				c.fields = append(c.fields, customInput{key, value})
			}
		}

		cases = append(cases, c)
	}

	if len(cases) == 0 {
		t.Fatal("buyer-cases.tsv has no cases")
	}

	return cases
}

// buyerKind says how the invoice identifies its buyer, in the words of the
// fixture; "unidentified" is a buyer with neither an id nor a known country.
func buyerKind(inv Invoice) (kind, code, id string) {
	switch {
	case inv.BuyerID != "" && inv.BuyerVAT && inv.BuyerCode == "PL":
		return "nip", "PL", inv.BuyerID
	case inv.BuyerID != "" && inv.BuyerVAT:
		// the fixture writes the VAT prefix: EL for Greece, which ryczalt keeps as GR
		code = inv.BuyerCode
		if code == "GR" {
			code = "EL"
		}

		return "vat", code, inv.BuyerID
	case inv.BuyerID != "":
		return "other", inv.BuyerCode, inv.BuyerID
	case inv.noBuyerID != "":
		return "none", inv.noBuyerID, ""
	}

	return "unidentified", "", ""
}

// ryczalt identifies the buyer of a draft as ksef-cli does, for the drafts
// ksef-cli converts; the ones it refuses are only read, whatever they make.
func TestSetBuyer(t *testing.T) {
	for _, c := range readBuyerCases(t) {
		t.Run(c.name, func(t *testing.T) {
			var inv Invoice
			inv.setBuyer(c.country, c.fields)

			kind, code, id := buyerKind(inv)
			if c.kind == "refused" {
				t.Logf("ksef-cli refuses this draft; ryczalt reads it as %s %q %q (badVAT %q)",
					kind, code, id, inv.badVAT)

				b := draftJSON(t, draftSpec{number: "INV-1", date: "2026-12-01", country: c.country, fields: c.fields})

				if _, _, err := ReadDraft(b); err != nil {
					t.Errorf("a draft ksef-cli refuses must still be readable: %v", err)
				}

				return
			}

			if kind != c.kind || code != c.code || id != c.id {
				t.Errorf("got %s %q %q, want %s %q %q", kind, code, id, c.kind, c.code, c.id)
			}
		})
	}
}
