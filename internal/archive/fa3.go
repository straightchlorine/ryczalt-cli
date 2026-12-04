package archive

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"
	"time"
)

// xmlRoot is the local name of the document element.
func xmlRoot(b []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	for {
		t, err := dec.Token()
		if err != nil {
			return "", err
		}

		if s, ok := t.(xml.StartElement); ok {
			return s.Name.Local, nil
		}
	}
}

var errUnreadable = errors.New("not readable XML")

// readFA reads an FA(3) invoice and returns its seller's NIP alongside.
// Only plain invoices (RodzajFaktury VAT) whose P_14_ VAT amounts are all zero
// or absent are taken. Corrections and advance invoices change revenue in ways
// the archive does not model. A VAT amount means the seller is not VAT-exempt.
// On an error the Invoice holds at most the Number, and the seller NIP is
// returned too unless the XML did not parse, which wraps errUnreadable.
func readFA(b []byte) (Invoice, string, error) {
	var f struct {
		Seller string  `xml:"Podmiot1>DaneIdentyfikacyjne>NIP"`
		Buyer  faBuyer `xml:"Podmiot2>DaneIdentyfikacyjne"`
		Fa     struct {
			Kind     string `xml:"RodzajFaktury"`
			P1       string `xml:"P_1"`
			P2       string `xml:"P_2"`
			P6       string `xml:"P_6"`
			P6Do     string `xml:"OkresFa>P_6_Do"`
			Currency string `xml:"KodWaluty"`
			P15      string `xml:"P_15"`
			Other    []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"Fa"`
		BuyerCountry string `xml:"Podmiot2>Adres>KodKraju"`
	}

	if err := xml.Unmarshal(b, &f); err != nil {
		return Invoice{}, "", fmt.Errorf("%w (%v)", errUnreadable, err)
	}

	fa := f.Fa
	number := strings.TrimSpace(fa.P2)
	seller := strings.TrimSpace(f.Seller)
	partial := Invoice{Number: number} // enough to name it in an error

	if kind := strings.TrimSpace(fa.Kind); kind != "VAT" {
		return partial, seller, fmt.Errorf("invoice %s is of kind %q; only VAT (a plain invoice) "+
			"is supported, corrections and advance invoices are not yet", number, kind)
	}

	for _, o := range fa.Other {
		if strings.HasPrefix(o.XMLName.Local, "P_14_") {
			if v, ok := new(big.Rat).SetString(strings.TrimSpace(o.Value)); !ok || v.Sign() != 0 {
				return partial, seller, fmt.Errorf("invoice %s charges VAT (%s), but ryczalt "+
					"handles VAT-exempt sellers only", number, o.XMLName.Local)
			}
		}
	}

	end := cmp.Or(strings.TrimSpace(fa.P6Do), strings.TrimSpace(fa.P6),
		strings.TrimSpace(fa.P1)) // no separate service date: the issue date is the service date
	issued, err1 := time.Parse(time.DateOnly, strings.TrimSpace(fa.P1))
	serviceEnd, err2 := time.Parse(time.DateOnly, end)
	total, ok := new(big.Rat).SetString(strings.TrimSpace(fa.P15))
	currency := strings.ToUpper(strings.TrimSpace(fa.Currency))

	if number == "" || err1 != nil || err2 != nil || !ok || !currencyCode.MatchString(currency) {
		return partial, seller, errors.New(
			"FA(3) without a readable P_1, P_2, P_6, P_15 or KodWaluty",
		)
	}

	inv := Invoice{
		Number:     number,
		Issued:     issued,
		ServiceEnd: serviceEnd,
		Currency:   currency,
		Total:      total,
	}

	setBuyerFA(&inv, f.Buyer, f.BuyerCountry)

	return inv, seller, nil
}
