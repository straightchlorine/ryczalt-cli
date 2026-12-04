package archive

import (
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// A service to a business in the EU is written with P_13_9 instead of
// P_13_7, "np II", the reverse-charge and exemption marks of the annotations,
// and the seller's country prefix; it reads as the exempt invoice does.
func TestReadFAEUService(t *testing.T) {
	buyer := "<Podmiot2><DaneIdentyfikacyjne><KodUE>DE</KodUE><NrVatUE>123456789</NrVatUE>" +
		"<Nazwa>Client GmbH</Nazwa></DaneIdentyfikacyjne></Podmiot2><Fa>"
	exempt := strings.Replace(archivetest.FA("INV-07", "2026-08-01", "2026-07-31"), "<Fa>", buyer, 1)

	service := strings.NewReplacer(
		"<Podmiot1><DaneIdentyfikacyjne>", "<Podmiot1><PrefiksPodatnika>PL</PrefiksPodatnika><DaneIdentyfikacyjne>",
		"<P_13_7>", "<P_13_9>", "</P_13_7>", "</P_13_9>",
		"<RodzajFaktury>", "<Adnotacje><P_16>2</P_16><P_17>2</P_17><P_18>1</P_18><P_18A>2</P_18A>"+
			"<Zwolnienie><P_19N>1</P_19N></Zwolnienie><NoweSrodkiTransportu><P_22N>1</P_22N></NoweSrodkiTransportu>"+
			"<P_23>2</P_23><PMarzy><P_PMarzyN>1</P_PMarzyN></PMarzy></Adnotacje><RodzajFaktury>",
		"</Fa>", "<FaWiersz><NrWierszaFa>1</NrWierszaFa><P_7>Services</P_7><P_12>np II</P_12></FaWiersz></Fa>",
	).Replace(exempt)

	for _, mark := range []string{"P_13_9", "np II", "<P_18>1</P_18>", "<P_19N>1</P_19N>", "PrefiksPodatnika"} {
		if !strings.Contains(service, mark) || strings.Contains(exempt, mark) {
			t.Fatalf("the test XML is not what it should be about %q:\n%s", mark, service)
		}
	}

	want, wantSeller, err := readFA([]byte(exempt))
	if err != nil {
		t.Fatal(err)
	}

	got, seller, err := readFA([]byte(service))
	if err != nil {
		t.Fatalf("the EU service invoice must read: %v", err)
	}

	if got.Number != want.Number || !got.Issued.Equal(want.Issued) || !got.ServiceEnd.Equal(want.ServiceEnd) ||
		got.Total.Cmp(want.Total) != 0 || got.Currency != want.Currency || seller != wantSeller {
		t.Errorf("got %+v %q, want %+v %q", got, seller, want, wantSeller)
	}

	if got.BuyerCode != "DE" || got.BuyerID != "123456789" || !got.BuyerVAT || got.BuyerCode != want.BuyerCode ||
		got.BuyerID != want.BuyerID || got.BuyerVAT != want.BuyerVAT {
		t.Errorf("buyer: got %q %q %v, want %q %q %v", got.BuyerCode, got.BuyerID, got.BuyerVAT,
			want.BuyerCode, want.BuyerID, want.BuyerVAT)
	}
}
