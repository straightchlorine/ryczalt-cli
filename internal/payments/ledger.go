// Package payments is the payments ledger: reading the payment files of an
// archive, appending rows to this device's file and adding up what was paid
// for a month. It knows no tax, no invoices and no commands.
package payments

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
)

// A Payment is one row of a payments file: a transfer, or the part of one, for
// one month and one kind, or a void row. Rows live in
// <archive>/YYYY/payments.<device>.csv, in the folder of the year paid. Each
// device appends only to its own file, so no file is written on two machines.
// A mistake is cancelled by a void row, never edited away.
type Payment struct {
	ID     string    // unique, e.g. 20261118-a1b2c3
	PaidOn time.Time // the day it was paid
	Period time.Time // the month it is for, first day
	Kind   string    // one of Kinds, or Void
	Grosze int64     // the amount; 0 in a void row
	Voids  string    // for kind void: the id it cancels
	source string    // the file it was read from, relative to the archive
}

// Kinds are the kinds of payment a row can record; a void row cancels one of
// them.
var Kinds = []string{"social", "health", "fpfs", "ryczalt"}

// Void is the kind of a row that cancels another row.
const Void = "void"

// CheckKind is nil when kind is one of Kinds or of also, else an error that
// lists what is accepted.
func CheckKind(kind string, also ...string) error {
	if slices.Contains(Kinds, kind) || slices.Contains(also, kind) {
		return nil
	}

	return fmt.Errorf("kind %q is not one of %s", kind, strings.Join(slices.Concat(Kinds, also), ", "))
}

// paymentsHeader is the first line of a payments file. A void row keeps the id
// it cancels in the note column; a payment row leaves it empty.
const paymentsHeader = "id,paid_on,period,kind,amount,note"

var (
	paymentsName = regexp.MustCompile(`^payments\.[A-Za-z0-9-]+\.csv$`)
	yearFolder   = regexp.MustCompile(`^\d{4}$`)
	unsafeInHost = regexp.MustCompile(`[^A-Za-z0-9-]`)
)

// Ledger is what the payments files of an archive hold.
type Ledger struct {
	Payments   []Payment // the rows that count, sorted by the day paid
	LeftOut    []Payment // the second record of a transfer recorded on two machines
	Warnings   []string
	Unreadable []string // files left out whole, relative to the archive
}

// Load reads every payments file in the archive. Voided rows and the second
// record of a transfer are not in Payments. A conflict copy, an unreadable
// file, a repeated id and a second record each give a warning. A caller that
// records or voids must refuse while Unreadable is not empty, because the rows
// of those files are in no list.
func Load(root string) (Ledger, error) {
	all, warns, unreadable, err := scanPaymentFiles(root)
	if err != nil {
		return Ledger{}, err
	}

	l := Ledger{Unreadable: unreadable}
	l.Payments, l.LeftOut, l.Warnings = mergePayments(all, warns)

	return l, nil
}

// payKey is what makes two payment rows one transfer when they carry
// different ids, as when it was recorded on two machines.
type payKey struct {
	paidOn, period time.Time
	kind           string
	grosze         int64
}

// fileKey is a payKey together with the file it was read from.
type fileKey struct {
	key    payKey
	source string
}

// scanPaymentFiles reads the rows of every payments file under root, in the
// order of the files. A file that looks like a sync conflict copy, or cannot
// be read, is left out with a warning. The unreadable result names the files
// that could not be read.
func scanPaymentFiles(root string) (all []Payment, warns, unreadable []string, err error) {
	years, err := os.ReadDir(root)
	if err != nil {
		return nil, nil, nil, err
	}

	for _, y := range years {
		if !y.IsDir() || !yearFolder.MatchString(y.Name()) {
			continue
		}

		files, err := os.ReadDir(filepath.Join(root, y.Name()))
		if err != nil {
			return nil, nil, nil, err
		}

		for _, f := range files {
			rel := filepath.Join(y.Name(), f.Name())
			if strings.HasPrefix(f.Name(), "payments.") && !paymentsName.MatchString(f.Name()) {
				warns = append(warns, rel+": looks like a sync conflict copy; merge it by hand and delete it")
				continue
			}
			if !paymentsName.MatchString(f.Name()) {
				continue
			}

			ps, err := readPaymentsFile(filepath.Join(root, rel), rel)
			if err != nil {
				warns = append(warns, fmt.Sprintf("%v; the whole file is left out until it is fixed", err))
				unreadable = append(unreadable, rel)
				continue
			}
			all = append(all, ps...)
		}
	}

	return all, warns, unreadable, nil
}

// mergePayments drops the void rows, the rows they void and the repeated ids
// from all. It also drops the second record of a transfer recorded on two
// machines and returns it in leftOut. A repeated id, a second record and a void
// of an id no file holds each append a warning to warns. The result is sorted
// by the day paid.
func mergePayments(all []Payment, warns []string) (out, leftOut []Payment, _ []string) {
	seen := map[string]Payment{}
	voided := map[string]bool{}
	for _, p := range all {
		if first, ok := seen[p.ID]; ok {
			warns = append(warns, repeatedID(first, p))
		} else {
			seen[p.ID] = p
		}

		if p.Kind == Void {
			voided[p.Voids] = true
		}
	}

	for _, p := range all {
		if _, ok := seen[p.Voids]; p.Kind == Void && !ok {
			warns = append(warns, fmt.Sprintf("void row %s (%s) cancels payment %q, which no payments file holds; "+
				"check the id", p.ID, p.source, p.Voids))
		}
	}

	// Rows of one transfer recorded on two machines count once. Two real
	// transfers with the same payKey in one file count twice. So for each
	// payKey the most rows that any one file holds count, whatever the order
	// of the files.
	done := map[string]bool{}
	twins := map[payKey]Payment{}
	kept := map[payKey]int{}
	inFile := map[fileKey]int{}
	for _, p := range all {
		if p.Kind == Void || voided[p.ID] || done[p.ID] {
			continue
		}
		done[p.ID] = true

		k := payKey{p.PaidOn, p.Period, p.Kind, p.Grosze}
		inFile[fileKey{k, p.source}]++
		if kept[k] >= inFile[fileKey{k, p.source}] {
			first := twins[k]
			warns = append(warns, fmt.Sprintf(
				"payment %s (%s) and %s (%s) have the same month, kind, amount and date: "+
					"only %s counts; if it was recorded twice, void either one and the other stays: "+
					"ryczalt void %s or ryczalt void %s",
				first.ID, first.source, p.ID, p.source, first.ID, first.ID, p.ID))
			leftOut = append(leftOut, p)
			continue
		}

		if kept[k] == 0 {
			twins[k] = p
		}

		kept[k]++
		out = append(out, p)
	}

	slices.SortStableFunc(out, func(a, b Payment) int { return a.PaidOn.Compare(b.PaidOn) })
	return out, leftOut, warns
}

// repeatedID is the warning for a second row with the id of first. Only first
// counts.
func repeatedID(first, p Payment) string {
	if first.PaidOn.Equal(p.PaidOn) && first.Period.Equal(p.Period) && first.Kind == p.Kind &&
		first.Grosze == p.Grosze && first.Voids == p.Voids {
		return fmt.Sprintf("payment id %s is in both %s and %s; counted once", p.ID, first.source, p.source)
	}

	return fmt.Sprintf("payment id %s is in both %s and %s with different rows; only the one in %s counts, "+
		"fix the other by hand", p.ID, first.source, p.source, first.source)
}

// readPaymentsFile reads one payments file. The first bad line makes the whole
// file unreadable, and the error names rel and the line.
func readPaymentsFile(path, rel string) ([]Payment, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	r := csv.NewReader(bytes.NewReader(b))
	header, err := r.Read()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}

	if strings.Join(header, ",") != paymentsHeader {
		return nil, fmt.Errorf("%s: first line must be %s", rel, paymentsHeader)
	}

	var out []Payment
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}

		// csv skips blank lines, so only the reader knows the line number
		line, _ := r.FieldPos(0)
		p, err := parseRow(row)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", rel, line, err)
		}

		p.source = rel
		out = append(out, p)
	}
}

// parseRow reads one row of a payments file; the header fixes its six fields.
func parseRow(r []string) (Payment, error) {
	paidOn, err1 := time.Parse(time.DateOnly, r[1])
	period, err2 := time.Parse("2006-01", r[2])
	if r[0] == "" || err1 != nil || err2 != nil {
		return Payment{}, errors.New("needs an id, a paid_on date and a period like 2026-10")
	}

	p := Payment{ID: r[0], PaidOn: paidOn, Period: period, Kind: r[3]}
	if p.Kind == Void {
		p.Voids = r[5]
		return p, nil
	}

	if err := CheckKind(p.Kind, Void); err != nil {
		return Payment{}, err
	}

	// A zero amount is accepted, so that a file holding one stays readable.
	var ok bool
	if p.Grosze, ok = money.Parse(r[4]); !ok {
		return Payment{}, fmt.Errorf("amount %q is not like 1758 or 830.58", r[4])
	}

	return p, nil
}

// check is nil when Load would accept the row back once it is written.
func (p Payment) check() error {
	switch {
	case p.ID == "":
		return errors.New("a payment row needs an id")
	case p.Kind == Void && p.Voids == "":
		return fmt.Errorf("void row %s names no payment", p.ID)
	case p.Grosze < 0:
		return fmt.Errorf("payment %s has a negative amount", p.ID)
	}

	return CheckKind(p.Kind, Void)
}

// paymentsRel is this device's payments file for the year of a day, relative to the archive.
func paymentsRel(paidOn time.Time) string {
	host, _ := os.Hostname()
	return filepath.Join(paidOn.Format("2006"), "payments."+safeHost(host)+".csv")
}

// Record appends rows to this device's file for each year paid and returns
// those files, relative to the archive, in the order in which each year first
// appears in rows. It writes nothing when a row is one Load would refuse, or
// when any of the files cannot be opened for appending.
func Record(root string, rows []Payment) ([]string, error) {
	var groups [][]Payment
	byYear := map[int]int{}
	for _, r := range rows {
		if err := r.check(); err != nil {
			return nil, err
		}

		i, ok := byYear[r.PaidOn.Year()]
		if !ok {
			i = len(groups)
			byYear[r.PaidOn.Year()] = i
			groups = append(groups, nil)
		}

		groups[i] = append(groups[i], r)
	}

	for _, g := range groups {
		if err := checkAppendable(filepath.Join(root, paymentsRel(g[0].PaidOn))); err != nil {
			return nil, err
		}
	}

	var files []string
	for _, g := range groups {
		rel, err := appendYear(root, g)
		if err != nil {
			return nil, err
		}

		files = append(files, rel)
	}

	return files, nil
}

// checkAppendable checks that one payments file can be opened for appending
// or created. It removes the year folder when it made it; a missing archive
// folder is made and stays.
func checkAppendable(path string) error {
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		defer func() { _ = os.Remove(dir) }() // the folder did not exist before this check
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	if _, err := os.Stat(path); err == nil {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}

		return f.Close()
	}

	probe, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}

		return fmt.Errorf("open %s: %w", path, err)
	}

	_ = probe.Close()
	return os.Remove(probe.Name())
}

// appendYear writes rows to this device's file for the year of their day, with
// one write. When the write fails it puts the file back as it was, or removes
// it if this call made it. A crash during the write can still leave a half
// line. All rows must be of one year.
func appendYear(root string, ps []Payment) (string, error) {
	rel := paymentsRel(ps[0].PaidOn)
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}

	var b strings.Builder
	existing, err := os.ReadFile(path)
	created := errors.Is(err, fs.ErrNotExist)
	switch {
	case created || (err == nil && len(existing) == 0):
		b.WriteString(paymentsHeader + "\n")
	case err != nil:
		return "", err
	case existing[len(existing)-1] != '\n':
		b.WriteString("\n") // the last line was left open, e.g. by a hand edit
	}

	w := csv.NewWriter(&b)
	for _, p := range ps {
		amount := ""
		if p.Kind != Void {
			amount = money.Decimal(p.Grosze)
		}

		if err := w.Write([]string{p.ID, p.PaidOn.Format(time.DateOnly), p.Period.Format("2006-01"), p.Kind, amount, p.Voids}); err != nil {
			return "", err
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}

	_, err = f.WriteString(b.String())
	if err == nil {
		err = f.Sync() // on disk before the command says the payment is recorded
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		if created {
			_ = os.Remove(path)
		} else {
			_ = os.Truncate(path, int64(len(existing)))
		}

		return "", err
	}

	return rel, nil
}

// NewID is a fresh id for a payment made on paidOn.
func NewID(paidOn time.Time) string {
	b := make([]byte, 3)
	rand.Read(b)
	return paidOn.Format("20060102") + "-" + hex.EncodeToString(b)
}

// VoidRows returns a void row dated today, without an id, for each id in ids,
// and fails when an id is not in all. all holds Payments and LeftOut of a
// Ledger, so either record of a transfer recorded twice can be voided. An id
// given twice is voided once.
func VoidRows(all []Payment, ids []string, today time.Time) ([]Payment, error) {
	var rows []Payment
	for _, id := range ids {
		if slices.ContainsFunc(rows, func(r Payment) bool { return r.Voids == id }) {
			continue
		}

		i := slices.IndexFunc(all, func(p Payment) bool { return p.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("no payment %s (or it is voided already)", id)
		}

		rows = append(rows, Payment{PaidOn: today, Period: all[i].Period, Kind: Void, Voids: id})
	}

	return rows, nil
}

// PaidFor sums the payments of one kind for the month that starts on period,
// which must be the first day at 00:00 UTC. It also returns the latest day
// paid and whether any payment matched.
func PaidFor(ps []Payment, period time.Time, kind string) (sum int64, last time.Time, ok bool) {
	for _, p := range ps {
		if p.Period.Equal(period) && p.Kind == kind {
			sum, ok = sum+p.Grosze, true
			if p.PaidOn.After(last) {
				last = p.PaidOn
			}
		}
	}

	return sum, last, ok
}

// safeHost is the hostname as it goes into a payments file name.
func safeHost(host string) string {
	host = unsafeInHost.ReplaceAllString(host, "-")
	if host == "" {
		return "local"
	}
	return host
}
