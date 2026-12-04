package archive

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
)

// maxFileSize is the most an invoice, UPO or meta.json is read at; a bigger
// file of those kinds is skipped with a warning.
const maxFileSize = 10 << 20

// records are what the files of an archive say, one list per kind of file,
// each in the order the walk met the files. Nothing in it is compared.
type records struct {
	drafts   []Invoice      // invoice.json
	sent     []Invoice      // FA(3) XML
	receipts []receiptEntry // the documents of every UPO
	metas    []receiptEntry // .ksef/meta.json
}

// Read reads the invoices in every YYYY-MM folder under root: FA(3) XML files
// anywhere in a folder, and the Invoify invoice.json at its top.
//
// An XML invoice counts only when its seller is nip, the ten digits FA(3)
// writes, so nip must be written that way. Other XML invoices, such as purchase
// invoices pulled from KSeF, are skipped with a finding. An invoice.json names
// no seller and always counts. A problem that may change the revenue is a Warn
// finding; a month folder that cannot be read, or two records of one invoice
// that differ, is an error.
func Read(root, nip string) ([]Invoice, []finding.Finding, error) {
	recs, found, err := scanArchive(root, nip)
	if err != nil {
		return nil, nil, err
	}

	out, merged, err := mergeArchive(recs)
	if err != nil {
		return nil, nil, err
	}

	found = append(found, merged...)

	// the merge walks maps, so sort to keep the order stable
	slices.SortStableFunc(found, func(a, b finding.Finding) int { return strings.Compare(a.Text, b.Text) })

	return out, found, nil
}

// findingList collects findings as they are made.
type findingList []finding.Finding

// warn adds a finding that may change the numbers, shown by status.
func (l *findingList) warn(format string, a ...any) {
	l.note(finding.Warn, "archive", format, a...)
}

// note adds a finding of any level and group; only check shows the quieter ones.
func (l *findingList) note(level finding.Level, group, format string, a ...any) {
	*l = append(*l, finding.Finding{Level: level, Group: group, Text: fmt.Sprintf(format, a...)})
}

// scanner reads the files of an archive into records.
type scanner struct {
	nip   string
	recs  records
	found findingList
}

// scanArchive walks the month folders under root and reads every file that
// may hold an invoice, a receipt or a session key. Its findings are the ones
// about a single file; how the files fit together is for mergeArchive.
func scanArchive(root, nip string) (records, []finding.Finding, error) {
	months, err := monthDirs(root)
	if err != nil {
		return records{}, nil, err
	}

	s := &scanner{nip: nip}
	for _, m := range months {
		if m.err != nil {
			s.found.warn("%s: %v; skipped", m.name, m.err)
			continue
		}

		err := filepath.WalkDir(m.dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}

			return s.file(m, path)
		})
		if err != nil {
			return records{}, nil, err
		}
	}

	return s.recs, s.found, nil
}

// file reads one file of a month folder, if it is one that matters.
func (s *scanner) file(m monthDir, path string) error {
	name := filepath.Base(path)
	r, _ := filepath.Rel(m.dir, path)
	rel := filepath.Join(m.name, r)

	if strings.Contains(name, ".sync-conflict-") {
		s.found.note(
			finding.Check,
			"archive",
			"%s: looks like a sync conflict copy; compare it with the original and delete it",
			rel,
		)
		return nil
	}

	if !strings.HasSuffix(name, ".xml") && r != DraftName && !isKSeFMeta(r) {
		return nil
	}

	info, err := os.Stat(path)
	if err != nil {
		s.found.warn("%s: %v; skipped", rel, err)
		return nil
	}

	// a FIFO would block ReadFile for ever
	if !info.Mode().IsRegular() {
		s.found.warn("%s: not a regular file; skipped", rel)
		return nil
	}

	if info.Size() > maxFileSize {
		s.found.warn("%s: larger than %d MB; skipped", rel, maxFileSize>>20)
		return nil
	}

	b, err := os.ReadFile(path)
	if err != nil {
		s.found.warn("%s: %v; skipped", rel, err)
		return nil
	}

	switch {
	case r == DraftName:
		s.draft(m.name, rel, b)
	case isKSeFMeta(r):
		s.meta(rel, b)
	case strings.HasSuffix(name, ".xml"):
		return s.xml(m.name, rel, b)
	}

	return nil
}

// draft reads an Invoify draft.
func (s *scanner) draft(folder, rel string, b []byte) {
	inv, found, err := ReadDraft(b)
	if err != nil {
		s.found.warn("%s: %v; skipped", rel, err)
		return
	}

	for _, f := range found {
		s.found.note(f.Level, "drafts", "%s: %s", rel, f.Text)
	}

	inv.folder, inv.Source, inv.fromDraft = folder, rel, true
	s.recs.drafts = append(s.recs.drafts, inv)
}

// meta reads a .ksef/meta.json.
func (s *scanner) meta(rel string, b []byte) {
	if holdsSessionKey(b) {
		s.found.note(finding.Check, "security", "%s", sessionKeyText(rel))
	}

	e, err := readMeta(b)
	if err != nil {
		s.found.warn("%s: %v; skipped", rel, err)
		return
	}

	s.recs.metas = append(s.recs.metas, e)
}

// xml reads an XML file: an FA(3) invoice or a UPO; any other XML is ignored.
func (s *scanner) xml(folder, rel string, b []byte) error {
	kind, err := xmlRoot(b)
	if err != nil {
		s.found.warn("%s: not readable XML (%v); skipped", rel, err)
		return nil
	}

	switch kind {
	case "Faktura":
		return s.invoiceXML(folder, rel, b)

	case "Potwierdzenie":
		docs, err := readUPO(b)
		if err != nil {
			s.found.warn("%s: %v; skipped", rel, err)
			return nil
		}

		s.recs.receipts = append(s.recs.receipts, docs...)
	}

	return nil
}

// invoiceXML reads an FA(3) invoice and keeps it when its seller is the user.
func (s *scanner) invoiceXML(folder, rel string, b []byte) error {
	inv, seller, err := readFA(b)
	switch {
	case errors.Is(err, errUnreadable): // e.g. a copy still syncing
		s.found.warn("%s: %v; skipped", rel, err)
		return nil
	case seller == "":
		s.found.warn("%s: invoice %s names no seller NIP; skipped", rel, inv.Number)
		return nil
	case seller != s.nip: // not yours, whatever it holds
		s.found.note(
			finding.Info,
			"archive",
			"%s: invoice %s was issued by NIP %s, not by you; skipped",
			rel,
			inv.Number,
			seller,
		)
		return nil
	case err != nil:
		return fmt.Errorf("%s: %w", rel, err)
	}

	inv.folder, inv.Source = folder, rel
	s.recs.sent = append(s.recs.sent, inv)

	return nil
}

// mergeArchive turns records into the invoices of the archive and the
// findings about how the records fit together. It reads no files.
func mergeArchive(r records) ([]Invoice, []finding.Finding, error) {
	draft, err := byNumber(r.drafts)
	if err != nil {
		return nil, nil, err
	}

	sent, err := byNumber(r.sent)
	if err != nil {
		return nil, nil, err
	}

	ksefOf := ksefNumbers(r)

	var found findingList
	out := draftsAgainstXML(draft, sent, ksefOf, &found)
	out = append(out, leftoverXML(draft, sent, ksefOf, &found)...)

	for i := range out {
		k := ksefOf[out[i].Number]
		out[i].KSeFNumber, out[i].ksefMode = k.number, k.mode
	}

	slices.SortFunc(out, func(a, b Invoice) int {
		return cmp.Or(a.Issued.Compare(b.Issued), strings.Compare(a.Number, b.Number))
	})

	return out, found, nil
}

// byNumber keys invoices by their number. A second copy is fine when it says
// the same; the copy send wrote, KSeFXMLName, is kept over others. One that
// differs is an error. Total must not be nil.
func byNumber(invs []Invoice) (map[string]Invoice, error) {
	byNum := map[string]Invoice{}
	for _, inv := range invs {
		prev, ok := byNum[inv.Number]
		if !ok {
			byNum[inv.Number] = inv
			continue
		}

		if diff := differ(prev, inv); diff != "" {
			return nil, fmt.Errorf("%s and %s are both invoice %s but differ in %s",
				prev.Source, inv.Source, inv.Number, diff)
		}

		sendName := KSeFXMLName(inv.Number)
		if filepath.Base(prev.Source) != sendName && filepath.Base(inv.Source) == sendName {
			byNum[inv.Number] = inv
		}
	}

	return byNum, nil
}

// ksefRef is the KSeF number of an invoice and the mode it was sent in.
type ksefRef struct{ number, mode string }

// ksefNumbers collects what the receipts say, by invoice number. A later UPO
// overrides only the fields it fills in; a meta.json only fills a missing KSeF
// number.
func ksefNumbers(r records) map[string]ksefRef {
	ksefOf := map[string]ksefRef{}
	set := func(e receiptEntry) {
		k := ksefOf[e.number]
		k.number = cmp.Or(e.ksefNumber, k.number)
		k.mode = cmp.Or(e.mode, k.mode)
		ksefOf[e.number] = k
	}

	for _, e := range r.receipts {
		set(e)
	}

	for _, e := range r.metas {
		if ksefOf[e.number].number == "" {
			set(e)
		}
	}

	return ksefOf
}

// draftsAgainstXML compares each draft with the XML of the same invoice. A
// draft with no XML is an invoice, and so is one whose XML is only prepared,
// with no KSeF number: that XML is removed from sent. Otherwise the XML
// is the invoice, and the draft only draws findings.
func draftsAgainstXML(draft, sent map[string]Invoice, ksefOf map[string]ksefRef, found *findingList) []Invoice {
	var out []Invoice
	for n, inv := range draft {
		if s, ok := sent[n]; ok {
			// the XML send writes before ksef-cli asks is not an issued invoice
			// until a KSeF number exists; until then the draft is the record
			if ksefOf[n].number == "" && s.Source == filepath.Join(filepath.Dir(inv.Source), KSeFXMLName(n)) {
				delete(sent, n)
				out = append(out, inv)
				continue
			}

			// the XML is what was issued, so the draft takes its issue date
			// here; a different date draws only the note below
			draftAsSent := inv
			draftAsSent.Issued = s.Issued
			if diff := differ(draftAsSent, s); diff != "" {
				found.warn(
					"%s: %s differs from the XML sent to KSeF (in %s) in %s; using the XML",
					n,
					inv.Source,
					s.folder,
					diff,
				)
			} else if !inv.Issued.Equal(s.Issued) {
				found.note(finding.Info, "drafts", "%s: %s is dated %s, the XML sent to KSeF %s", n, inv.Source,
					inv.Issued.Format(time.DateOnly), s.Issued.Format(time.DateOnly))
			}

			continue
		}

		out = append(out, inv)
	}

	return out
}

// leftoverXML returns the XML invoices left in sent. It warns about a ksef-*.xml
// issued from the KSeF start on that has no receipt, no KSeF number and no
// draft of the same number in its folder.
func leftoverXML(draft, sent map[string]Invoice, ksefOf map[string]ksefRef, found *findingList) []Invoice {
	var out []Invoice
	for n, inv := range sent {
		d, hasDraft := draft[n]
		sameFolder := hasDraft && filepath.Dir(d.Source) == filepath.Dir(inv.Source)
		if ksefOf[n].number == "" && isKSeFXML(inv.Source) && !sameFolder &&
			!inv.Issued.Before(ksefStart) {
			inv.noReceipt = true
			found.warn("%s: %s has no receipt and no KSeF number, and is counted as issued; "+
				"if it was sent, fetch the receipt with ksef status SESSION %s; if it never was, delete it",
				n, inv.Source, receiptName(inv.Source))
		}

		out = append(out, inv)
	}

	return out
}
