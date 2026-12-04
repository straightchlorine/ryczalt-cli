package archive

import (
	"slices"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

func TestCheckInvoices(t *testing.T) {
	inv := func(number, issued, end, ksefNumber, mode string) Invoice {
		return Invoice{Number: number, Issued: day(t, issued), ServiceEnd: day(t, end), KSeFNumber: ksefNumber, ksefMode: mode}
	}

	got := findingsText(CheckInvoices([]Invoice{
		inv("OLD", "2026-03-02", "2026-02-28", "", ""), // before KSeF: nothing to check
		inv("NONE", "2026-04-01", "2026-03-31", "", ""),
		inv("META", "2026-05-23", "2026-04-30", "K", ""),
		inv("OFF", "2026-06-01", "2026-05-31", "K", "Offline"),
		inv("ON", "2026-07-01", "2026-06-30", "K", "Online"),
		{Number: "PREP", Issued: day(t, "2026-08-01"), ServiceEnd: day(t, "2026-07-31"), noReceipt: true},
	}))

	want := strings.Join([]string{
		"check KSeF NONE: no KSeF number in the archive (UPO or .ksef/meta.json)",
		"info KSeF META: no UPO kept, the KSeF number comes from .ksef/meta.json",
		"check invoicing META: issued 2026-05-23, after the deadline 2026-05-15 (art. 106i ust. 1 ustawy o VAT)",
		"info KSeF OFF: KSeF recorded it as Offline, sent after its issue date",
	}, "\n")

	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Before the KSeF start only the KSeF group is skipped: a late invoice and an
// EU buyer without a VAT number are found at any date.
func TestCheckInvoicesBeforeKSeF(t *testing.T) {
	got := findingsText(CheckInvoices([]Invoice{
		{
			Number: "OLD", Issued: day(t, "2026-03-20"), ServiceEnd: day(t, "2026-02-28"),
			BuyerCode: "DE", BuyerID: "HRB 12345",
		},
	}))

	want := "check invoicing OLD: the EU buyer is identified by DE HRB 12345 and not by a VAT number. " +
		"The revenue register needs the buyer's tax identifier, " +
		"and for services to a business in the EU that is its VAT number.\n" +
		"check invoicing OLD: issued 2026-03-20, after the deadline 2026-03-16 (art. 106i ust. 1 ustawy o VAT)"

	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// An XML with BrakID and an EU country, and a draft with no id, are found
// like a buyer with another id; a buyer outside the EU is not.
func TestCheckInvoicesBuyerWithoutID(t *testing.T) {
	brak := func(number, country string) string {
		return strings.Replace(archivetest.FA(number, "2026-06-01", "2026-05-31"), "</Podmiot1>",
			"</Podmiot1><Podmiot2><DaneIdentyfikacyjne><BrakID>1</BrakID><Nazwa>X</Nazwa></DaneIdentyfikacyjne>"+
				"<Adres><KodKraju>"+country+"</KodKraju><AdresL1>Strasse 1</AdresL1></Adres></Podmiot2>", 1)
	}

	root := archivetest.WriteTree(t, map[string]string{
		"2026-06/ksef-EU.xml":     brak("EU", "DE"),
		"2026-06/ksef-EU.upo.xml": archivetest.UPO([2]string{"EU", "K-EU"}),
		"2026-06/ksef-US.xml":     brak("US", "US"),
		"2026-06/ksef-US.upo.xml": archivetest.UPO([2]string{"US", "K-US"}),
		"2026-04/invoice.json": `{"receiver":{"country":"Germany"},"details":` +
			`{"invoiceNumber":"DRAFT","invoiceDate":"2026-04-01","currency":"EUR","totalAmount":1}}`,
		"2026-04/.ksef/meta.json": `{"invoice_number":"DRAFT","ksef_number":"K-D"}`,
	})

	invs, _, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, f := range CheckInvoices(invs) {
		if strings.Contains(f.Text, "the EU buyer") {
			got = append(got, f.Text)
		}
	}

	slices.Sort(got)
	tail := " and not by a VAT number. The revenue register needs the buyer's tax identifier, " +
		"and for services to a business in the EU that is its VAT number."
	want := []string{
		"DRAFT: the EU buyer is identified by nothing (BrakID)" + tail,
		"EU: the EU buyer is identified by nothing (BrakID)" + tail,
	}

	if !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// A VAT number typed without its country prefix, or with a prefix and a
// malformed rest, is an identifier that was typed, so check says what is wrong
// with it instead of "nothing". The words are true for both.
func TestCheckInvoicesVATWithoutPrefix(t *testing.T) {
	cases := []string{"123456789", "DE-450511115"}

	for _, vat := range cases {
		root := archivetest.WriteTree(t, map[string]string{
			"2026-06/invoice.json": `{"receiver":{"country":"Germany","customInputs":[{"key":"VAT","value":"` + vat + `"}]},` +
				`"details":{"invoiceNumber":"DRAFT","invoiceDate":"2026-06-01","currency":"EUR","totalAmount":1}}`,
			"2026-06/.ksef/meta.json": `{"invoice_number":"DRAFT","ksef_number":"K-D"}`,
		})

		invs, _, err := Read(root, archivetest.NIP)
		if err != nil {
			t.Fatal(err)
		}

		var got []string
		for _, f := range CheckInvoices(invs) {
			if strings.Contains(f.Text, "the EU buyer") {
				got = append(got, f.Text)
			}
		}

		want := []string{`DRAFT: the EU buyer's VAT number "` + vat + `" is not a valid VAT number ` +
			`(two letters of the country, then 1 to 12 letters or digits), so it is not read as one and the buyer is ` +
			`identified by nothing (BrakID). Write it with the prefix of the country, like DE123456789.`}
		if !slices.Equal(got, want) {
			t.Errorf("got\n%q\nwant\n%q", got, want)
		}
	}
}

// The 15th of the month after the service, moved past days off.
func TestInvoiceDeadline(t *testing.T) {
	cases := []struct {
		end       time.Time
		want, why string
	}{
		{time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC), "2026-06-15", "Monday"},
		{time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC), "2026-02-16", "15 February 2026 is a Sunday"},
		{time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), "2027-01-15", "December into January, Friday"},
		{time.Date(2025, 7, 31, 0, 0, 0, 0, time.UTC), "2025-08-18", "15 August 2025 is a holiday on a Friday, then a weekend"},
	}

	for _, c := range cases {
		if got := InvoiceDeadline(c.end).Format(time.DateOnly); got != c.want {
			t.Errorf("InvoiceDeadline(%s) = %s, want %s (%s)", c.end.Format(time.DateOnly), got, c.want, c.why)
		}
	}
}
