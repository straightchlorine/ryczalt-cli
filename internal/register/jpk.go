package register

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// jpkNS is the JPK_EWP(4) namespace; etdNS the MF data types it builds on.
const (
	jpkNS = "http://jpk.mf.gov.pl/wzor/2024/10/30/10301/"
	etdNS = "http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/"
)

// JPK is the year's register as JPK_EWP(4). purpose is CelZlozenia: 1 for a
// first file, 2 for a correction. It refuses what the schema would reject, so
// a file it returns is one the tax office can take.
func JPK(c config.Config, rows []Row, year int, purpose int, created time.Time) ([]byte, error) {
	if err := checkJPK(c, rows, purpose); err != nil {
		return nil, err
	}

	var b bytes.Buffer
	esc := func(s string) string {
		var e bytes.Buffer
		_ = xml.EscapeText(&e, []byte(s)) // a bytes.Buffer cannot fail
		return e.String()
	}

	// an empty value is left out; checkJPK has made sure no required one is empty
	el := func(indent, name, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%s<%s>%s</%s>\n", indent, name, esc(value), name)
		}
	}

	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	fmt.Fprintf(&b, "<JPK xmlns=\"%s\" xmlns:etd=\"%s\">\n", jpkNS, etdNS)
	b.WriteString("  <Naglowek>\n")
	b.WriteString(
		`    <KodFormularza kodSystemowy="JPK_EWP (4)" wersjaSchemy="1-0">JPK_EWP</KodFormularza>` + "\n",
	)

	el("    ", "WariantFormularza", "4")
	el("    ", "CelZlozenia", strconv.Itoa(purpose))
	el("    ", "DataWytworzeniaJPK", created.UTC().Format("2006-01-02T15:04:05Z"))
	el("    ", "DataOd", fmt.Sprintf("%d-01-01", year))
	el("    ", "DataDo", fmt.Sprintf("%d-12-31", year))
	el("    ", "KodUrzedu", c.JPK.TaxOffice)
	b.WriteString("  </Naglowek>\n")

	b.WriteString("  <Podmiot1 rola=\"Podatnik\">\n    <OsobaFizyczna>\n")
	el("      ", "etd:NIP", c.NIP)
	el("      ", "etd:ImiePierwsze", c.JPK.FirstName)
	el("      ", "etd:Nazwisko", c.JPK.Surname)
	el("      ", "etd:DataUrodzenia", c.JPK.BirthDate)
	el("      ", "Email", c.JPK.Email)
	b.WriteString("    </OsobaFizyczna>\n  </Podmiot1>\n")

	var total int64
	for _, r := range rows {
		b.WriteString("  <EWPWiersz>\n")
		el("    ", "K_1", strconv.Itoa(r.Lp))
		el("    ", "K_2", r.Entered.Format(time.DateOnly))
		el("    ", "K_3", r.Revenue.Format(time.DateOnly))
		el("    ", "K_4", r.Doc)
		el("    ", "K_5", r.KSeF)

		if r.Buyer != "" {
			el("    ", "K_6", r.Country)
			el("    ", "K_7", r.Buyer)
		}

		el("    ", "K_8", money.Decimal(r.Grosze))
		el("    ", "K_9", r.Rate)
		el("    ", "K_10", r.Note)
		b.WriteString("  </EWPWiersz>\n")
		total += r.Grosze
	}

	b.WriteString("  <EWPCtrl>\n")
	el("    ", "LiczbaWierszy", strconv.Itoa(len(rows)))
	el("    ", "SumaPrzychodow", money.Decimal(total))
	b.WriteString("  </EWPCtrl>\n</JPK>\n")

	return b.Bytes(), nil
}

// checkJPK finds what would make the file fail the schema: a purpose other
// than 1 or 2, no rows, taxpayer data missing from c, a row without a document
// number or with a rate that is not a ryczałt rate.
func checkJPK(c config.Config, rows []Row, purpose int) error {
	if purpose != 1 && purpose != 2 {
		return fmt.Errorf("CelZlozenia %d is not 1 or 2", purpose)
	}

	if len(rows) == 0 {
		return errors.New("the register has no rows, and a JPK_EWP file needs at least one")
	}

	missing := c.JPK.Missing()
	if c.NIP == "" {
		missing = append(missing, "tax.nip")
	}
	if len(missing) > 0 {
		return fmt.Errorf("a JPK_EWP file needs %s in the config", strings.Join(missing, ", "))
	}

	for _, r := range rows {
		switch {
		case r.Doc == "":
			return fmt.Errorf("row %d has no document number", r.Lp)
		case !slices.Contains(rules.RyczaltRates, r.Rate):
			return fmt.Errorf("%s: %q is not a ryczałt rate", r.Doc, r.Rate)
		}
	}

	return nil
}
