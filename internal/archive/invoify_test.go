package archive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// Invoify writes the date as a timestamp, and as the day shown on the PDF
// once the PDF is made. All forms read the same.
func TestReadDraftDates(t *testing.T) {
	cases := []string{
		"2026-12-01T00:00:00.000Z",
		"December 1, 2026",
		"2026-12-01",
		"2026-11-30T23:00:00.000Z", // Warsaw midnight, written in UTC
		" December 1, 2026 ",
	}

	for _, date := range cases {
		inv, _, err := ReadDraft([]byte(archivetest.Invoify("INV-12", date)))
		if err != nil {
			t.Errorf("%q: %v", date, err)
			continue
		}

		if got := summary([]Invoice{inv}); got != "INV-12 2026-12-01 2026-11-30 EUR 3333.00   " {
			t.Errorf("%q: got %q", date, got)
		}
	}
}

// A date Invoify does not write, or one that does not exist, is an error.
func TestReadDraftBadDate(t *testing.T) {
	cases := []string{"1st of December", "November 31, 2026"}

	for _, date := range cases {
		_, _, err := ReadDraft([]byte(archivetest.Invoify("INV-12", date)))
		if want := `invoice date "` + date + `" is not a date Invoify writes`; err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

// The work ends on the last day of the month the period sentence in the
// payment terms names, when that month is the issue month or at most
// MaxLateMonths before it. Otherwise it ends on the last day of the month
// before the issue, and a sentence that is not used is reported.
func TestReadDraftPeriod(t *testing.T) {
	cases := []struct{ name, date, terms, wantEnd, wantNote string }{
		{"issued on the last day of the work", "2026-11-30T00:00:00.000Z",
			"Services rendered from 01 November 2026 to 30 November 2026.\nDue in 7 days.", "2026-11-30",
			`the payment terms say "from 01 November 2026 to 30 November 2026", so the work counts for 2026-11 and not for 2026-10, the month before the invoice date 2026-11-30; if the sentence is left over from an earlier invoice, correct it`},
		{"issued two months after the work", "2026-12-01T00:00:00.000Z",
			"from 01 October 2026 to 31 October 2026", "2026-10-31",
			`the payment terms say "from 01 October 2026 to 31 October 2026", so the work counts for 2026-10 and not for 2026-11, the month before the invoice date 2026-12-01; if the sentence is left over from an earlier invoice, correct it`},
		{"period in the next month's invoice", "2026-12-01T00:00:00.000Z",
			"from 01 November 2026 to 30 November 2026", "2026-11-30", ""},
		{"no sentence", "2026-12-01T00:00:00.000Z", "Due in 7 days.", "2026-11-30", ""},
		{"no payment terms", "2026-12-01T00:00:00.000Z", "", "2026-11-30", ""},
		{"a date that is not one", "2026-12-01T00:00:00.000Z", "from 01 Smarch 2026 to 31 Smarch 2026", "2026-11-30",
			`the payment terms say "from 01 Smarch 2026 to 31 Smarch 2026", the invoice is dated 2026-12-01; counting the work as 2026-11 instead`},
		{"wrong year", "2026-01-02T00:00:00.000Z", "from 01 January 2025 to 31 January 2025", "2025-12-31",
			`the payment terms say "from 01 January 2025 to 31 January 2025", the invoice is dated 2026-01-02; counting the work as 2025-12 instead`},
		{"wrong year, February", "2026-02-02T00:00:00.000Z", "from 01 January 2025 to 31 January 2025", "2026-01-31",
			`the payment terms say "from 01 January 2025 to 31 January 2025", the invoice is dated 2026-02-02; counting the work as 2026-01 instead`},
		{"misspelt month", "2026-03-02T00:00:00.000Z", "from 01 February 2026 to 28 Feburary 2026", "2026-02-28",
			`the payment terms say "from 01 February 2026 to 28 Feburary 2026", the invoice is dated 2026-03-02; counting the work as 2026-02 instead`},
		{"wrong day", "2026-06-01T00:00:00.000Z", "from 01 May 2026 to 30 May 2026", "2026-05-31", ""},
		{"a day that does not exist", "2026-12-01T00:00:00.000Z", "from 01 October 2026 to 31 November 2026", "2026-11-30", ""},
		{"a day that does not exist, another month", "2026-12-01T00:00:00.000Z", "from 01 October 2026 to 31 September 2026",
			"2026-09-30", `the payment terms say "from 01 October 2026 to 31 September 2026", so the work counts for 2026-09 and not for 2026-11, the month before the invoice date 2026-12-01; if the sentence is left over from an earlier invoice, correct it`},
		{"late, inside the range", "2026-12-03T00:00:00.000Z", "from 01 October 2026 to 31 October 2026", "2026-10-31",
			`the payment terms say "from 01 October 2026 to 31 October 2026", so the work counts for 2026-10 and not for 2026-11, the month before the invoice date 2026-12-03; if the sentence is left over from an earlier invoice, correct it`},
		{"four months after", "2026-12-03T00:00:00.000Z", "from 01 August 2026 to 31 August 2026", "2026-11-30",
			`the payment terms say "from 01 August 2026 to 31 August 2026", the invoice is dated 2026-12-03; counting the work as 2026-11 instead`},
		{"a month ahead", "2026-11-30T00:00:00.000Z", "from 01 December 2026 to 31 December 2026", "2026-10-31",
			`the payment terms say "from 01 December 2026 to 31 December 2026", the invoice is dated 2026-11-30; counting the work as 2026-10 instead`},
	}

	for _, c := range cases {
		draft := draftJSON(t, draftSpec{number: "INV-1", date: c.date, terms: c.terms})

		inv, notes, err := ReadDraft(draft)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		if got := inv.ServiceEnd.Format(time.DateOnly); got != c.wantEnd {
			t.Errorf("%s: work ends %s, want %s", c.name, got, c.wantEnd)
		}

		var note string
		if len(notes) > 0 {
			note = notes[0].Text
		}

		if len(notes) > 1 || note != c.wantNote {
			t.Errorf("%s: notes %q, want %q", c.name, notes, c.wantNote)
		}
	}
}

// A template whose description and payment terms lack the sentences gets a
// note for each, and the rest of the draft is still written.
func TestNextDraftWithoutSentences(t *testing.T) {
	tmpl := strings.NewReplacer("exchange rate on 29.09.2026: 14574.54 PLN", "see the rate",
		"from 01 September 2026 to 30 September 2026", "for September").Replace(archivetest.InvoifyTemplate)
	fields := DraftFields{
		Issued:      day(t, "2026-11-02"),
		Due:         day(t, "2026-11-09"),
		ServiceFrom: day(t, "2026-10-01"),
		ServiceTo:   day(t, "2026-10-31"),
		RateDate:    "2026-10-30",
		PLN:         1465020,
	}

	_, notes, err := NextDraft([]byte(tmpl), "X", fields)
	if err != nil || len(notes) != 2 {
		t.Errorf("want two notes to edit by hand, got %q %v", notes, err)
	}
}

func TestNextNumber(t *testing.T) {
	cases := []struct {
		name, prev, given, want, wantErr string
	}{
		{"renumbered", "DEV-2026-10-001", "", "DEV-2026-11-001", ""},
		{"given", "DEV-2026-10-001", "X/7", "X/7", ""},
		{"a number with no month in it", "7/2026", "", "", "cannot tell the next number from 7/2026; give --number"},
	}

	for _, c := range cases {
		prev := Invoice{Number: c.prev, Issued: day(t, "2026-10-01")}

		got, err := NextNumber(prev, c.given, "2026-11")
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: got %v, want %q", c.name, err, c.wantErr)
			}

			continue
		}

		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

// Only an invoice.json with no KSeF number, issued from the KSeF start on, is
// still to send.
func TestUnsentDrafts(t *testing.T) {
	after := ksefStart.AddDate(0, 1, 0)
	invs := []Invoice{
		{Number: "draft", Source: "2026-05/invoice.json", fromDraft: true, Issued: after},
		{Number: "sent", Source: "2026-05/invoice.json", fromDraft: true, Issued: after,
			KSeFNumber: "5260250274-20260501-ABCDEF123456-AB"},
		{Number: "xml", Source: "2026-05/ksef-INV.xml", Issued: after},
		{Number: "early", Source: "2026-02/invoice.json", fromDraft: true, Issued: ksefStart.AddDate(0, -1, 0)},
	}

	got := UnsentDrafts(invs)
	if len(got) != 1 || got[0].Number != "draft" {
		t.Errorf("got %+v, want the draft only", got)
	}
}

// The KSeF start day itself is already in: the day before is not offered, the
// day itself is.
func TestUnsentDraftsAtTheksefStart(t *testing.T) {
	invs := []Invoice{
		{Number: "eve", Source: "2026-03/invoice.json", fromDraft: true, Issued: ksefStart.AddDate(0, 0, -1)},
		{Number: "first", Source: "2026-04/invoice.json", fromDraft: true, Issued: ksefStart},
	}

	got := UnsentDrafts(invs)
	if len(got) != 1 || got[0].Number != "first" {
		t.Errorf("got %+v, want the draft of the first day only", got)
	}
}

// A draft with a field of the wrong kind is described in plain words with the
// name of the field in the draft, and never with the name of a Go type.
func TestReadDraftWrongKind(t *testing.T) {
	cases := []struct{ name, draft, want string }{
		{"customInputs is a string", `{"receiver":{"customInputs":"x"}}`,
			"not an Invoify draft: the field receiver.customInputs is of the wrong kind (a string given)"},
		{"country is a number", `{"receiver":{"country":5}}`,
			"not an Invoify draft: the field receiver.country is of the wrong kind (a number given)"},
		{"payment terms is true or false", `{"details":{"paymentTerms":true}}`,
			"not an Invoify draft: the field details.paymentTerms is of the wrong kind (true or false given)"},
		{"details is an array", `{"details":[]}`,
			"not an Invoify draft: the field details is of the wrong kind (an array given)"},
		{"the file is an array", `[]`,
			"not an Invoify draft: a JSON object is expected, but the file holds an array"},
	}

	for _, c := range cases {
		_, _, err := ReadDraft([]byte(c.draft))
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", c.name, err, c.want)
		}
	}
}

// The date of the exchange rate goes into the description of the invoice, so
// one that is not a date is an error.
func TestNextDraftBadRateDate(t *testing.T) {
	fields := DraftFields{
		Issued:      day(t, "2026-11-02"),
		Due:         day(t, "2026-11-09"),
		ServiceFrom: day(t, "2026-10-01"),
		ServiceTo:   day(t, "2026-10-31"),
		RateDate:    "30.10.2026",
		PLN:         1465020,
	}

	_, _, err := NextDraft([]byte(archivetest.InvoifyTemplate), "X", fields)
	if want := `the exchange rate date "30.10.2026" is not a date like 2026-10-30`; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

// The template is the newest month folder before the new one whose draft can
// be read; a newer draft that cannot be read is passed over without a word.
func TestLatestDraft(t *testing.T) {
	good := archivetest.Invoify("INV-1", "2026-09-01")
	bad := `{"details":{"invoiceNumber":"INV-2","invoiceDate":"2026-10-01","currency":"EUR","totalAmount":"abc"}}`

	root := archivetest.WriteTree(t, map[string]string{
		"2026-08/invoice.json": good,
		"2026-09/invoice.json": good,
		"2026-10/invoice.json": bad,
		"2026-12/invoice.json": good,
	})

	cases := []struct{ name, folder, want string }{
		{"the newest is unreadable", "2026-11", "2026-09/invoice.json"},
		{"the month itself is not before it", "2026-10", "2026-09/invoice.json"},
	}

	for _, c := range cases {
		got, err := LatestDraft(root, c.folder)
		if want := filepath.Join(root, c.want); err != nil || got != want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, want)
		}
	}

	// a month folder that is a symlink is a month folder
	linked := archivetest.WriteTree(t, map[string]string{"elsewhere/invoice.json": good})
	if err := os.Symlink(filepath.Join(linked, "elsewhere"), filepath.Join(linked, "2026-07")); err != nil {
		t.Fatal(err)
	}

	if got, err := LatestDraft(linked, "2026-11"); err != nil || got != filepath.Join(linked, "2026-07", "invoice.json") {
		t.Errorf("symlinked month: got %q, %v", got, err)
	}
}

// With no month folder before the new one that holds a draft, there is nothing
// to start from.
func TestLatestDraftNone(t *testing.T) {
	later := archivetest.WriteTree(t, map[string]string{"2026-12/invoice.json": archivetest.Invoify("INV-1", "2026-12-01")})
	empty := t.TempDir()

	cases := []struct{ name, root, folder string }{
		{"only later months", later, "2026-08"},
		{"no month folders", empty, "2026-11"},
	}

	for _, c := range cases {
		got, err := LatestDraft(c.root, c.folder)
		if want := "no invoice.json before " + c.folder + " in " + c.root + " to start from"; err == nil || err.Error() != want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, want)
		}
	}
}
