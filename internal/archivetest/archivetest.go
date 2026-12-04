// Package archivetest builds the files the tests of the archive and the
// commands read: FA(3), UPO and Invoify fixtures with placeholder data,
// and a tree of them in a temporary directory. It imports no other package of
// this module.
package archivetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// NIP is a placeholder seller NIP with a valid check digit.
const NIP = "5260250274"

// FAFrom is an FA(3) invoice with placeholder data; extra goes inside <Fa>.
// p6 is a date, or "from..to" for a period; the invoice is in EUR with a total
// of 3333.00.
func FAFrom(seller, number, issued, p6, extra string) string {
	period := "<P_6>" + p6 + "</P_6>"
	if from, to, ok := strings.Cut(p6, ".."); ok {
		period = "<OkresFa><P_6_Od>" + from + "</P_6_Od><P_6_Do>" + to + "</P_6_Do></OkresFa>"
	}

	return `<?xml version="1.0" encoding="UTF-8"?>
<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/">
<Podmiot1><DaneIdentyfikacyjne><NIP>` + seller + `</NIP></DaneIdentyfikacyjne></Podmiot1>
<Fa><KodWaluty>EUR</KodWaluty><P_1>` + issued + `</P_1><P_2>` + number + `</P_2>` + period +
		`<P_13_7>3333.00</P_13_7><P_15>3333.00</P_15>` + extra + `<RodzajFaktury>VAT</RodzajFaktury></Fa></Faktura>`
}

// FA is an FA(3) invoice of the placeholder seller NIP, with no extra elements.
func FA(number, issued, p6 string) string { return FAFrom(NIP, number, issued, p6, "") }

// UPO is a UPO that confirms the invoices given as {number, KSeF number} pairs;
// every document is marked as sent Offline.
func UPO(docs ...[2]string) string {
	s := `<Potwierdzenie xmlns="http://upo.schematy.mf.gov.pl/KSeF/v4-3">`
	for _, d := range docs {
		s += `<Dokument><NumerKSeFDokumentu>` + d[1] + `</NumerKSeFDokumentu><NumerFaktury>` + d[0] +
			`</NumerFaktury><TrybWysylki>Offline</TrybWysylki></Dokument>`
	}

	return s + `</Potwierdzenie>`
}

// Invoify is a minimal Invoify draft in EUR with a total of 3333. number and
// date are written unescaped, so they must not contain quotes.
func Invoify(number, date string) string {
	return `{"details":{"invoiceNumber":"` + number + `","invoiceDate":"` + date + `","currency":"eur","totalAmount":3333}}`
}

// WriteTree writes the files, named relative to a new temporary directory, and
// returns that directory.
func WriteTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

// InvoifyTemplate is an Invoify export in the shape the archive has, with
// placeholder data.
const InvoifyTemplate = `{"sender":{"name":"Seller","customInputs":[{"key":"NIP","value":"5260250274"}]},
"receiver":{"name":"Client GmbH","country":"Germany"},
"details":{"invoiceLogo":"data:image/png;base64,AAAA","invoiceNumber":"DEV-2026-10-001",
"invoiceDate":"2026-10-01T00:00:00.000Z","dueDate":"2026-10-08T00:00:00.000Z","currency":"EUR",
"items":[{"name":"Software Engineering","description":"Amount in PLN calculated at the National Bank of Poland exchange rate on 29.09.2026: 14574.54 PLN","quantity":"1","unitPrice":"3333","total":"3333.00"}],
"additionalNotes":"Phase 2 of the project.","paymentTerms":"This invoice covers services rendered from 01 September 2026 to 30 September 2026.\nPayment due within 7 days.",
"subTotal":3333,"totalAmount":3333,"pdfTemplate":2,"signature":{"data":"x"}}}`
