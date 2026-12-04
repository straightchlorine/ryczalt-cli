package archive

import (
	"encoding/json"
	"encoding/xml"
	"strings"
)

// receiptEntry is what a UPO or a .ksef/meta.json says about one invoice.
type receiptEntry struct {
	number     string // the invoice number
	ksefNumber string // "" if the file has none
	mode       string // TrybWysylki; a meta.json has none
}

// readUPO reads the documents a UPO confirms, those with an invoice number.
func readUPO(b []byte) ([]receiptEntry, error) {
	var u struct {
		Docs []struct {
			Number string `xml:"NumerFaktury"`
			KSeF   string `xml:"NumerKSeFDokumentu"`
			Mode   string `xml:"TrybWysylki"`
		} `xml:"Dokument"`
	}

	if err := xml.Unmarshal(b, &u); err != nil {
		return nil, err
	}

	var out []receiptEntry
	for _, d := range u.Docs {
		if n := strings.TrimSpace(d.Number); n != "" {
			out = append(out, receiptEntry{n, strings.TrimSpace(d.KSeF), strings.TrimSpace(d.Mode)})
		}
	}

	return out, nil
}

// readMeta reads a .ksef/meta.json.
func readMeta(b []byte) (receiptEntry, error) {
	var m struct{ Invoice_number, Ksef_number string }
	if err := json.Unmarshal(b, &m); err != nil {
		return receiptEntry{}, err
	}

	return receiptEntry{number: strings.TrimSpace(m.Invoice_number), ksefNumber: strings.TrimSpace(m.Ksef_number)}, nil
}
