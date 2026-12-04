package archive

import (
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// The archive layouts written by the bash tools and by ksef-cli, with placeholder data.
func TestRead(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		// before KSeF: Invoify only; 23:00 UTC on 28 February is midnight of 1 March in Warsaw
		"2026-03/invoice.json":          archivetest.Invoify("INV-03", "2026-02-28T23:00:00.000Z"),
		"2026-03/invoice-mine.json":     archivetest.Invoify("INV-03", "2026-03-05T00:00:00.000Z"),
		"2026-03/a050z260313.xml":       `<tabela_kursow typ="A"></tabela_kursow>`,
		"2026-01/invoice.json":          `{"details":{"invoiceNumber":"INV-01","invoiceDate":null}}`,
		"2026-02/invoice.json":          `{"details":{"invoiceDate":"2026-02-01T00:00:00.000Z"}}`,
		"tax-logs/2026-03/invoice.json": archivetest.Invoify("NOT-AN-INVOICE", "2026-03-01T00:00:00.000Z"),
		// sent by hand: XML named by KSeF number, sitting in the next month's folder
		"2026-04/invoice.json":    archivetest.Invoify("INV-04", "2026-04-01T00:00:00.000Z"),
		"2026-04/.ksef/meta.json": `{"invoice_number":"INV-04","ksef_number":"KSEF-04","aes_key_hex":"00"}`,
		"2026-05/KSEF-04.xml":     archivetest.FA("INV-04", "2026-04-02", "2026-03-31"),
		"2026-05/KSEF-05.xml":     archivetest.FA("INV-05", "2026-05-23", "2026-04-01..2026-04-30"),
		// a draft whose total differs from what was sent
		"2026-07/invoice.json":        strings.Replace(archivetest.Invoify("INV-07", "2026-07-01T00:00:00.000Z"), "3333}", "3300}", 1),
		"2026-07/ksef-INV-07.xml":     archivetest.FA("INV-07", "2026-07-01", "2026-06-30"),
		"2026-07/ksef-INV-07.upo.xml": archivetest.UPO([2]string{"INV-07", "KSEF-07"}),
		// bash ksef tool: .ksef/ with the XML twice, meta.json and the UPO
		"2026-06/invoice.json":        archivetest.Invoify("INV-06", "2026-06-01T00:00:00.000Z"),
		"2026-06/.ksef/fa3.xml":       archivetest.FA("INV-06", "2026-06-01", "2026-05-31"),
		"2026-06/.ksef/ksef-copy.xml": strings.Replace(archivetest.FA("INV-06", "2026-06-01", "2026-05-31"), "3333.00", "3333", 2),
		"2026-06/.ksef/meta.json":     `{"invoice_number":"INV-06","ksef_number":"KSEF-06"}`,
		"2026-06/.ksef/upo.xml":       archivetest.UPO([2]string{"INV-06", ""}), // an empty number keeps meta.json's
		// ksef-cli: XML and UPO side by side
		"2026-11/ksef-INV-11.xml":     archivetest.FA("INV-11", "2026-11-01", "2026-10-31"),
		"2026-11/ksef-INV-11.upo.xml": archivetest.UPO([2]string{"INV-11", "KSEF-11"}),
		// a purchase invoice, an NBP table and a file that is not XML
		"2026-11/purchase.xml":    archivetest.FAFrom("1234563218", "THEIRS-1", "2026-11-03", "2026-11-03", ""),
		"2026-11/a212z261030.xml": `<?xml version="1.0" encoding="ISO-8859-2"?><tabela_kursow typ="A"/>`,
		"2026-11/notes.xml":       "not xml at all",
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	want := strings.Join([]string{
		"INV-03 2026-03-01 2026-02-28 EUR 3333.00 2026-03/invoice.json  ",
		"INV-04 2026-04-02 2026-03-31 EUR 3333.00 2026-05/KSEF-04.xml KSEF-04 ",
		"INV-05 2026-05-23 2026-04-30 EUR 3333.00 2026-05/KSEF-05.xml  ",
		"INV-06 2026-06-01 2026-05-31 EUR 3333.00 2026-06/.ksef/fa3.xml KSEF-06 Offline",
		"INV-07 2026-07-01 2026-06-30 EUR 3333.00 2026-07/ksef-INV-07.xml KSEF-07 Offline",
		"INV-11 2026-11-01 2026-10-31 EUR 3333.00 2026-11/ksef-INV-11.xml KSEF-11 Offline",
	}, "\n")

	if got := summary(got); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	wantFound := strings.Join([]string{
		"warn archive 2026-01/invoice.json: invoice date \"\" is not a date Invoify writes; skipped",
		"warn archive 2026-02/invoice.json: no invoice number; skipped",
		"check security 2026-04/.ksef/meta.json: KSeF session key in clear text; delete aes_key_hex and aes_iv_hex",
		"warn archive 2026-11/notes.xml: not readable XML (EOF); skipped",
		"info archive 2026-11/purchase.xml: invoice THEIRS-1 was issued by NIP 1234563218, not by you; skipped",
		"info drafts INV-04: 2026-04/invoice.json is dated 2026-04-01, the XML sent to KSeF 2026-04-02",
		"warn archive INV-07: 2026-07/invoice.json differs from the XML sent to KSeF (in 2026-07) in total (3300.00 vs 3333.00); using the XML",
	}, "\n")

	if got := findingsText(found); got != wantFound {
		t.Errorf("findings:\n%s\nwant\n%s", got, wantFound)
	}
}

// The XML that send writes before ksef-cli asks is not an issued invoice: with
// no KSeF number the draft beside it is the record, and a corrected draft is
// not reported as differing from an XML nobody sent.
func TestReadPreparedXML(t *testing.T) {
	changed := func(number, date string) string {
		return strings.Replace(archivetest.Invoify(number, date+"T00:00:00.000Z"), "3333}", "3300}", 1)
	}

	root := archivetest.WriteTree(t, map[string]string{
		// the draft differs from the XML send prepared
		"2026-08/invoice.json":    changed("INV-08", "2026-08-01"),
		"2026-08/ksef-INV-08.xml": archivetest.FA("INV-08", "2026-08-01", "2026-07-31"),
		// the same, but the receipt came: the XML is what was issued
		"2026-09/invoice.json":        changed("INV-09", "2026-09-01"),
		"2026-09/ksef-INV-09.xml":     archivetest.FA("INV-09", "2026-09-01", "2026-08-31"),
		"2026-09/ksef-INV-09.upo.xml": archivetest.UPO([2]string{"INV-09", "KSEF-09"}),
		// not the file send would write for this draft
		"2026-10/invoice.json": changed("INV-10", "2026-10-01"),
		"2026-10/copy.xml":     archivetest.FA("INV-10", "2026-10-01", "2026-09-30"),
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	want := strings.Join([]string{
		"INV-08 2026-08-01 2026-07-31 EUR 3300.00 2026-08/invoice.json  ",
		"INV-09 2026-09-01 2026-08-31 EUR 3333.00 2026-09/ksef-INV-09.xml KSEF-09 Offline",
		"INV-10 2026-10-01 2026-09-30 EUR 3333.00 2026-10/copy.xml  ",
	}, "\n")

	if got := summary(got); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	wantFound := strings.Join([]string{
		"warn archive INV-09: 2026-09/invoice.json differs from the XML sent to KSeF (in 2026-09) in total (3300.00 vs 3333.00); using the XML",
		"warn archive INV-10: 2026-10/invoice.json differs from the XML sent to KSeF (in 2026-10) in total (3300.00 vs 3333.00); using the XML",
	}, "\n")

	if got := findingsText(found); got != wantFound {
		t.Errorf("got\n%s\nwant\n%s", got, wantFound)
	}
}

// A ksef-*.xml with no KSeF number that no draft beside it explains is
// counted as issued, so it is reported once, with what to do about it.
func TestReadLeftoverXML(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		// the draft has another number than the XML send prepared
		"2026-08/invoice.json":    archivetest.Invoify("INV-08B", "2026-08-01T00:00:00.000Z"),
		"2026-08/ksef-INV-08.xml": archivetest.FA("INV-08", "2026-08-01", "2026-07-31"),
		// no draft at all
		"2026-09/ksef-INV-09.xml": archivetest.FA("INV-09", "2026-09-01", "2026-08-31"),
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %d invoices, %v", len(got), err)
	}

	want := "warn archive INV-08: 2026-08/ksef-INV-08.xml has no receipt and no KSeF number, and is counted as issued; " +
		"if it was sent, fetch the receipt with ksef status SESSION 2026-08/ksef-INV-08.upo.xml; if it never was, delete it\n" +
		"warn archive INV-09: 2026-09/ksef-INV-09.xml has no receipt and no KSeF number, and is counted as issued; " +
		"if it was sent, fetch the receipt with ksef status SESSION 2026-09/ksef-INV-09.upo.xml; if it never was, delete it"

	if got := findingsText(found); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	// check adds nothing for them on top: one line per invoice
	var noNumber []string
	for _, f := range CheckInvoices(got) {
		if strings.Contains(f.Text, "no KSeF number in the archive") {
			noNumber = append(noNumber, f.Text)
		}
	}

	if len(noNumber) != 1 || !strings.HasPrefix(noNumber[0], "INV-08B:") {
		t.Errorf("no-KSeF-number lines: %q, want only the draft's", noNumber)
	}
}

func TestReadEdges(t *testing.T) {
	// a UPO for several invoices, same-day invoices in a fixed order, and a
	// month folder that is a symlink
	root := archivetest.WriteTree(t, map[string]string{
		"2026-06/b.xml":   archivetest.FA("INV-B", "2026-06-01", "2026-05-31"),
		"2026-06/a.xml":   archivetest.FA("INV-A", "2026-06-01", "2026-05-31"),
		"2026-06/upo.xml": archivetest.UPO([2]string{"INV-A", "K-A"}, [2]string{"INV-B", "K-B"}),
		"elsewhere/c.xml": archivetest.FA("INV-C", "2026-07-01", "2026-06-30"),
	})

	if err := os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(root, "2026-07")); err != nil {
		t.Fatal(err)
	}

	got, found, err := Read(root, archivetest.NIP)
	if err != nil || len(found) > 0 {
		t.Fatal(err, found)
	}

	want := "INV-A 2026-06-01 2026-05-31 EUR 3333.00 2026-06/a.xml K-A Offline\n" +
		"INV-B 2026-06-01 2026-05-31 EUR 3333.00 2026-06/b.xml K-B Offline\n" +
		"INV-C 2026-07-01 2026-06-30 EUR 3333.00 2026-07/c.xml  "
	if s := summary(got); s != want {
		t.Errorf("got\n%s\nwant\n%s", s, want)
	}
}

func TestReadErrors(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"two XMLs differ": {map[string]string{
			"2026-06/.ksef/fa3.xml":   archivetest.FA("INV-06", "2026-06-01", "2026-05-31"),
			"2026-07/ksef-INV-06.xml": archivetest.FA("INV-06", "2026-06-02", "2026-05-31"),
		}, "are both invoice INV-06 but differ in issue date"},
		"two invoice.json differ": {map[string]string{
			"2026-03/invoice.json": archivetest.Invoify("INV-1", "2026-03-05T00:00:00.000Z"),
			"2026-04/invoice.json": archivetest.Invoify("INV-1", "2026-04-05T00:00:00.000Z"),
		}, "are both invoice INV-1 but differ in issue date (2026-03-05 vs 2026-04-05), service end"},
		"correction": {map[string]string{
			"2026-06/k.xml": strings.Replace(archivetest.FA("KOR-1", "2026-06-01", "2026-05-31"), ">VAT<", ">KOR<", 1),
		}, `invoice KOR-1 is of kind "KOR"`},
		"VAT charged": {map[string]string{
			"2026-06/v.xml": archivetest.FAFrom(archivetest.NIP, "INV-V", "2026-06-01", "2026-05-31", "<P_14_1>23.00</P_14_1>"),
		}, "invoice INV-V charges VAT (P_14_1)"},
		"no currency": {map[string]string{
			"2026-06/c.xml": strings.Replace(archivetest.FA("INV-C", "2026-06-01", "2026-05-31"), "EUR", "", 1),
		}, "without a readable"},
	}

	for name, c := range cases {
		_, _, err := Read(archivetest.WriteTree(t, c.files), archivetest.NIP)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}

	// identical copies, and a zero VAT amount, are fine
	root := archivetest.WriteTree(t, map[string]string{
		"2026-03/invoice.json": archivetest.Invoify("INV-1", "2026-03-05T00:00:00.000Z"),
		"2026-04/invoice.json": archivetest.Invoify("INV-1", "2026-03-05T00:00:00.000Z"),
		"2026-06/v.xml":        archivetest.FAFrom(archivetest.NIP, "INV-V", "2026-06-01", "2026-05-31", "<P_14_1>0.00</P_14_1>"),
	})

	if got, _, err := Read(root, archivetest.NIP); err != nil || len(got) != 2 {
		t.Errorf("got %d invoices, %v", len(got), err)
	}
}

// Half-written files are skipped with a warning (a copy still syncing);
// anything another seller issued is skipped whatever it holds.
func TestReadSkips(t *testing.T) {
	theirs := archivetest.FAFrom("1234563218", "P-1", "2026-06-01", "2026-05-31", "<P_14_1>230.00</P_14_1>")
	root := archivetest.WriteTree(t, map[string]string{
		"2026-06/t.xml":        "<Faktura><Fa>",
		"2026-06/l.xml":        `<?xml version="1.0" encoding="ISO-8859-2"?><Faktura><Fa/></Faktura>`,
		"2026-06/vat.xml":      theirs,
		"2026-06/kor.xml":      strings.Replace(archivetest.FAFrom("1234563218", "P-2", "2026-06-01", "2026-05-31", ""), ">VAT<", ">KOR<", 1),
		"2026-06/mine.xml":     archivetest.FA("INV-06", "2026-06-01", "2026-05-31"),
		"2026-06/nothing.json": "{}",
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d invoices, %v", len(got), err)
	}

	cases := []string{
		"warn archive 2026-06/l.xml: not readable XML",
		"warn archive 2026-06/t.xml: not readable XML",
		"info archive 2026-06/kor.xml: invoice P-2 was issued by NIP 1234563218",
		"info archive 2026-06/vat.xml: invoice P-1 was issued by NIP 1234563218",
	}

	text := findingsText(found)
	for _, want := range cases {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
}

// Syncthing's conflict copies are not invoices: they are skipped, and check
// says to compare each with the original.
func TestReadConflictCopies(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/ksef-INV-11.xml":                                           archivetest.FA("INV-11", "2026-11-01", "2026-10-31"),
		"2026-11/ksef-INV-11.upo.xml":                                       archivetest.UPO([2]string{"INV-11", "K-11"}),
		"2026-11/ksef-INV-11.sync-conflict-20261201-101010-ABCDEFG.xml":     archivetest.FA("INV-11", "2026-11-02", "2026-10-31"),
		"2026-11/invoice.sync-conflict-20261201-101010-ABCDEFG.json":        archivetest.Invoify("INV-11", "2026-11-05T00:00:00.000Z"),
		"2026-11/.ksef/meta.sync-conflict-20261201-101010-ABCDEFG.json":     `{"invoice_number":"INV-11","aes_key_hex":"00"}`,
		"2026-11/ksef-INV-11.upo.sync-conflict-20261201-101010-ABCDEFG.xml": archivetest.UPO([2]string{"INV-11", "K-OTHER"}),
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	if s := summary(got); s != "INV-11 2026-11-01 2026-10-31 EUR 3333.00 2026-11/ksef-INV-11.xml K-11 Offline" {
		t.Errorf("got\n%s", s)
	}

	cases := []string{
		"2026-11/.ksef/meta.sync-conflict-20261201-101010-ABCDEFG.json",
		"2026-11/invoice.sync-conflict-20261201-101010-ABCDEFG.json",
		"2026-11/ksef-INV-11.sync-conflict-20261201-101010-ABCDEFG.xml",
		"2026-11/ksef-INV-11.upo.sync-conflict-20261201-101010-ABCDEFG.xml",
	}

	var want []string
	for _, name := range cases {
		want = append(want, "check archive "+name+": looks like a sync conflict copy; compare it with the original and delete it")
	}

	if text := findingsText(found); text != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant\n%s", text, strings.Join(want, "\n"))
	}
}

// Before ksefStart no receipt exists to fetch, so an XML with no receipt is
// counted as issued and is not reported.
func TestReadLeftoverXMLBeforeKSeF(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-03/ksef-INV-03.xml": archivetest.FA("INV-03", "2026-03-02", "2026-02-28"),
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil || len(got) != 1 || got[0].noReceipt || len(found) != 0 {
		t.Errorf("got %+v, %v, %v", got, found, err)
	}
}

// A copy of the XML that send wrote, identical to it, does not take its place:
// with no KSeF number the draft is still the record and nothing differs.
func TestReadPreparedXMLWithCopy(t *testing.T) {
	prepared := archivetest.FA("INV-08", "2026-08-01", "2026-07-31")
	root := archivetest.WriteTree(t, map[string]string{
		"2026-08/invoice.json":    strings.Replace(archivetest.Invoify("INV-08", "2026-08-01T00:00:00.000Z"), "3333}", "3300}", 1),
		"2026-08/ksef-INV-08.xml": prepared,
		"2026-08/.ksef/fa3.xml":   prepared, // the walk meets it first
	})

	got, found, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	want := "INV-08 2026-08-01 2026-07-31 EUR 3300.00 2026-08/invoice.json  "
	if s := summary(got); s != want || len(found) != 0 {
		t.Errorf("got\n%s\n%s\nwant\n%s", s, findingsText(found), want)
	}
}

// A file bigger than maxFileSize is skipped with a warning, not read.
func TestReadSkipsLargeFile(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-05/invoice.json": strings.Repeat("x", maxFileSize+1),
	})

	got, found, err := Read(root, archivetest.NIP)

	want := "warn archive 2026-05/invoice.json: larger than 10 MB; skipped"
	if err != nil || len(got) != 0 || findingsText(found) != want {
		t.Errorf("got %v\n%s\n%v", got, findingsText(found), err)
	}
}

// A file that is not a regular file is skipped with a warning; reading a FIFO
// would block for ever.
func TestReadSkipsFIFO(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-07/notes.txt": "x"})
	if err := syscall.Mkfifo(filepath.Join(root, "2026-07", "ksef-X.xml"), 0o644); err != nil {
		t.Skip(err)
	}

	got, found, err := Read(root, archivetest.NIP)

	want := "warn archive 2026-07/ksef-X.xml: not a regular file; skipped"
	if err != nil || len(got) != 0 || findingsText(found) != want {
		t.Errorf("got %v\n%s\n%v", got, findingsText(found), err)
	}
}

// A month folder that cannot be resolved is skipped with a warning, and the
// other months are still read.
func TestReadDanglingMonthFolder(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-07/ksef-INV-07.xml":     archivetest.FA("INV-07", "2026-07-01", "2026-06-30"),
		"2026-07/ksef-INV-07.upo.xml": archivetest.UPO([2]string{"INV-07", "K-07"}),
	})
	if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "2026-08")); err != nil {
		t.Fatal(err)
	}

	got, found, err := Read(root, archivetest.NIP)
	if err != nil || len(got) != 1 || got[0].Number != "INV-07" {
		t.Fatalf("got %v, %v", got, err)
	}

	text := findingsText(found)
	if !strings.HasPrefix(text, "warn archive 2026-08: ") || !strings.HasSuffix(text, "; skipped") || len(found) != 1 {
		t.Errorf("findings:\n%s", text)
	}
}

// A period sentence that is not used is one information finding in the drafts
// group, naming the file.
func TestReadPeriodNote(t *testing.T) {
	draft := draftJSON(t, draftSpec{
		number: "INV-9", date: "2026-03-02T00:00:00.000Z", terms: "from 01 February 2026 to 28 Feburary 2026",
	})
	root := archivetest.WriteTree(t, map[string]string{"2026-03/invoice.json": string(draft)})

	_, found, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	want := `info drafts 2026-03/invoice.json: the payment terms say "from 01 February 2026 to 28 Feburary 2026", ` +
		`the invoice is dated 2026-03-02; counting the work as 2026-02 instead`
	if got := findingsText(found); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A period sentence that moves the work off the month before the issue date is
// a check finding. A day that does not exist does not matter.
func TestReadPeriodMovesTheMonth(t *testing.T) {
	draft := draftJSON(t, draftSpec{
		number: "INV-9", date: "2026-12-01T00:00:00.000Z", terms: "from 01 October 2026 to 31 October 2026",
	})
	root := archivetest.WriteTree(t, map[string]string{"2026-12/invoice.json": string(draft)})

	invs, found, err := Read(root, archivetest.NIP)
	if err != nil || len(invs) != 1 || invs[0].ServiceEnd.Format(time.DateOnly) != "2026-10-31" {
		t.Fatalf("got %v, %v", invs, err)
	}

	want := `check drafts 2026-12/invoice.json: the payment terms say "from 01 October 2026 to 31 October 2026", ` +
		`so the work counts for 2026-10 and not for 2026-11, the month before the invoice date 2026-12-01; ` +
		`if the sentence is left over from an earlier invoice, correct it`
	if got := findingsText(found); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	// the month before the issue date is the usual one: nothing to say
	draft = draftJSON(t, draftSpec{
		number: "INV-9", date: "2026-12-01T00:00:00.000Z", terms: "from 01 November 2026 to 31 November 2026",
	})
	root = archivetest.WriteTree(t, map[string]string{"2026-12/invoice.json": string(draft)})

	invs, found, err = Read(root, archivetest.NIP)
	if err != nil || len(found) != 0 || invs[0].ServiceEnd.Format(time.DateOnly) != "2026-11-30" {
		t.Errorf("got %v, %v, %v", invs, found, err)
	}
}

// invoiceRecord is an invoice as the scan hands it to the merge.
func invoiceRecord(t *testing.T, number, issued, source string) Invoice {
	t.Helper()

	return Invoice{
		Number:     number,
		folder:     filepath.Dir(source),
		Source:     source,
		Issued:     day(t, issued),
		ServiceEnd: day(t, issued),
		Currency:   "EUR",
		Total:      big.NewRat(3333, 1),
	}
}

// The merge needs no files: records built here come out as the invoices and
// the findings the read of an archive would give.
func TestMergeArchive(t *testing.T) {
	t.Run("a UPO overrides the receipts before it, a meta.json only fills a gap", func(t *testing.T) {
		got, found, err := mergeArchive(records{
			sent: []Invoice{
				invoiceRecord(t, "A", "2026-06-02", "2026-06/ksef-A.xml"),
				invoiceRecord(t, "B", "2026-07-02", "2026-07/ksef-B.xml"),
			},
			receipts: []receiptEntry{{"A", "K-1", "Offline"}, {"A", "K-2", ""}, {"A", "", "Online"}},
			metas:    []receiptEntry{{"A", "K-OLD", ""}, {"B", "K-B1", ""}, {"B", "K-B2", ""}},
		})
		if err != nil || len(found) != 0 {
			t.Fatalf("got %v %v", found, err)
		}

		want := "A 2026-06-02 2026-06-02 EUR 3333.00 2026-06/ksef-A.xml K-2 Online\n" +
			"B 2026-07-02 2026-07-02 EUR 3333.00 2026-07/ksef-B.xml K-B1 "
		if s := summary(got); s != want {
			t.Errorf("got\n%s\nwant\n%s", s, want)
		}
	})

	t.Run("a draft and its prepared XML are one invoice, the draft", func(t *testing.T) {
		got, found, err := mergeArchive(records{
			drafts: []Invoice{invoiceRecord(t, "A", "2026-06-02", "2026-06/invoice.json")},
			sent:   []Invoice{invoiceRecord(t, "A", "2026-06-02", "2026-06/ksef-A.xml")},
		})
		if err != nil || len(found) != 0 || len(got) != 1 || got[0].Source != "2026-06/invoice.json" {
			t.Errorf("got %v %v %v", got, found, err)
		}
	})

	t.Run("a draft that differs from the XML sent is reported, the XML is used", func(t *testing.T) {
		draft := invoiceRecord(t, "A", "2026-06-02", "2026-06/invoice.json")
		draft.Total = big.NewRat(100, 1)

		got, found, err := mergeArchive(records{
			drafts:   []Invoice{draft},
			sent:     []Invoice{invoiceRecord(t, "A", "2026-06-02", "2026-06/ksef-A.xml")},
			receipts: []receiptEntry{{"A", "K-1", "Online"}},
		})

		want := "warn archive A: 2026-06/invoice.json differs from the XML sent to KSeF (in 2026-06) " +
			"in total (100.00 vs 3333.00); using the XML"
		if err != nil || len(got) != 1 || got[0].Source != "2026-06/ksef-A.xml" || findingsText(found) != want {
			t.Errorf("got %v\n%s\n%v", got, findingsText(found), err)
		}
	})

	t.Run("an XML with no receipt is counted and reported", func(t *testing.T) {
		got, found, err := mergeArchive(records{sent: []Invoice{invoiceRecord(t, "A", "2026-06-02", "2026-06/ksef-A.xml")}})

		want := "warn archive A: 2026-06/ksef-A.xml has no receipt and no KSeF number, and is counted as issued; " +
			"if it was sent, fetch the receipt with ksef status SESSION 2026-06/ksef-A.upo.xml; if it never was, delete it"
		if err != nil || len(got) != 1 || !got[0].noReceipt || findingsText(found) != want {
			t.Errorf("got %v\n%s\n%v", got, findingsText(found), err)
		}
	})

	t.Run("two copies that say the same are one invoice, two that differ are an error", func(t *testing.T) {
		a := invoiceRecord(t, "A", "2026-06-02", "2026-06/ksef-A.xml")
		b := invoiceRecord(t, "A", "2026-06-02", "2026-06/other/ksef-A.xml")

		got, _, err := mergeArchive(records{sent: []Invoice{a, b}})
		if err != nil || len(got) != 1 {
			t.Errorf("got %v %v", got, err)
		}

		b.Total = big.NewRat(1, 1)
		if _, _, err := mergeArchive(records{sent: []Invoice{a, b}}); err == nil ||
			!strings.Contains(err.Error(), "2026-06/ksef-A.xml and 2026-06/other/ksef-A.xml are both invoice A but differ in total") {
			t.Errorf("got %v", err)
		}
	})
}

// A meta.json that does not parse but names the key is reported as holding it,
// the same as the upload check reports it, besides the warning that it is
// skipped.
func TestReadMalformedMetaWithKey(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-09/.ksef/meta.json": `{"invoice_number":"A","aes_key_hex":"00",}`,
	})

	_, found, err := Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, f := range found {
		got = append(got, string(f.Level)+" "+f.Group)
	}

	// one finding for the key, one for the file that does not parse
	want := []string{"check security", "warn archive"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	if text := findingsText(found); !strings.Contains(text, sessionKeyText("2026-09/.ksef/meta.json")) {
		t.Errorf("findings:\n%s", text)
	}
}
