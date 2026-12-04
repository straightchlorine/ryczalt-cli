package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// pickDraft is the invoice a send is about: of the drafts from the KSeF start
// on that have no KSeF number yet, the one for the work of month (YYYY-MM)
// when one is named, else the only one.
func pickDraft(invs []archive.Invoice, month string, named bool) (archive.Invoice, error) {
	todo := archive.UnsentDrafts(invs)

	if named {
		m, err := time.Parse("2006-01", month)
		if err != nil {
			return archive.Invoice{}, usagef("month %q is not like 2026-11", month)
		}

		todo = slices.DeleteFunc(todo, func(inv archive.Invoice) bool {
			return inv.ServiceEnd.Year() != m.Year() || inv.ServiceEnd.Month() != m.Month()
		})
	}

	switch {
	case len(todo) == 0 && named:
		return archive.Invoice{}, errors.New("no invoice for work in " + month + " is waiting to be sent")
	case len(todo) == 0:
		return archive.Invoice{}, errors.New("no invoice waiting to be sent (every invoice.json has a KSeF number)")
	case len(todo) > 1:
		var names []string
		for _, inv := range todo {
			names = append(names, inv.Number+" ("+inv.ServiceEnd.Format("2006-01")+")")
		}
		return archive.Invoice{}, usagef("several invoices wait to be sent: %s; name the month of work",
			strings.Join(names, ", "))
	}

	return todo[0], nil
}

// sendRate is the NBP rate to pass to ksef, so that the XML carries the rate
// the revenue register uses. A PLN invoice has none, so it gets the zero rate.
// Without it ksef-cli would choose its own rate date.
func sendRate(inv archive.Invoice, pln tax.PLNFunc) (nbp.Rate, error) {
	if inv.Currency == "PLN" {
		return nbp.Rate{}, nil
	}

	_, rate, err := pln(inv)
	return rate, err
}

// sendJob is what a send needs once the invoice is picked and ksef-cli is
// checked: the invoice and its draft, the files ksef writes beside it, the rate
// and the settings of ksef-cli. leftOver says the XML was there before the send.
type sendJob struct {
	inv      archive.Invoice
	src      string
	out      string
	upo      string
	rate     nbp.Rate
	settings map[string]string
	leftOver bool
}

// prepareSend picks the invoice to send and checks everything that can be
// checked before ksef asks: that it is not sent already, that ksef-cli can say
// its settings, and that the rate is known.
func prepareSend(c config.Config, month string, named bool) (sendJob, error) {
	invs, _, err := archive.Read(c.Archive, c.NIP)
	if err != nil {
		return sendJob{}, err
	}

	inv, err := pickDraft(invs, month, named)
	if err != nil {
		return sendJob{}, err
	}

	src := filepath.Join(c.Archive, inv.Source)
	out := filepath.Join(filepath.Dir(src), archive.KSeFXMLName(inv.Number))
	upo := filepath.Join(filepath.Dir(src), archive.KSeFReceiptName(inv.Number))
	if _, err := os.Stat(upo); err == nil {
		return sendJob{}, fmt.Errorf("%s exists: %s looks sent already", upo, inv.Number)
	}

	// A ksef-cli without the config command also exits 0 without a receipt when
	// KSeF took the invoice but the receipt could not be saved, and settleSend
	// would then remove the XML. A ksef-cli that has the command exits 0 without
	// a receipt only when the user declined.
	settings, err := ksefConfig(c)
	var missing *ksefMissing
	var exited *exec.ExitError
	switch {
	case errors.As(err, &missing):
		return sendJob{}, err
	case errors.As(err, &exited):
		return sendJob{}, fmt.Errorf("%w; ryczalt send needs a ksef-cli newer than 0.8.0", err)
	case err != nil:
		return sendJob{}, err
	case settings["env"] == "":
		return sendJob{}, errors.New("ksef config printed no env=; refusing to send")
	}

	rate, err := sendRate(inv, plnLookup(c))
	if err != nil {
		return sendJob{}, err
	}

	// ksef-cli writes the XML before it asks, so an XML found now is from an
	// earlier send that did not finish
	_, err = os.Stat(out)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return sendJob{}, err
	}

	return sendJob{inv, src, out, upo, rate, settings, err == nil}, nil
}

// printSendNotices says what the user should know before ksef asks: the
// environment, any convert_options, the rate, and an XML left by an earlier send.
func printSendNotices(w *report, j sendJob) {
	if env := j.settings["env"]; env != "" && env != "prod" {
		w.printf("%s ksef-cli is set to env=%s: this goes to the KSeF %s environment, not to the real one\n",
			tag(w, yellow, "WARN"), env, env)
	}
	if opts := j.settings["convert_options"]; opts != "" {
		w.printf("%s ksef-cli has convert_options=%s: they apply to this invoice too\n",
			tag(w, yellow, "WARN"), opts)
	}

	if j.inv.Currency != "PLN" {
		w.printf("%s rate %s PLN per %s, NBP table %s of %s, as in the revenue register\n",
			tag(w, cyan, "INFO"), j.rate.Mid, j.inv.Currency, j.rate.Table, j.rate.Date)
	}

	if j.leftOver {
		w.printf("%s %s is left from an earlier send that did not finish; ksef-cli sends the same file "+
			"again when the invoice has not changed, and KSeF then answers with its receipt if it already holds the invoice\n",
			tag(w, cyan, "INFO"), filepath.Base(j.out))
	}
}

// settleSend says whether the invoice was sent, after ksef exited 0. A receipt
// beside the XML means it was. Without one the user declined, so the XML ksef
// prepared is removed once the user agrees, unless it existed before the send.
// A leftover XML would count as an issued invoice once the draft is renumbered
// or moved. Any other error from looking for the receipt is returned, and the
// XML is kept.
func settleSend(w *report, out, upo string, leftOver, yes bool) (sent bool, err error) {
	_, statErr := os.Stat(upo)
	if statErr == nil {
		return true, nil
	}

	if !errors.Is(statErr, fs.ErrNotExist) {
		return false, statErr
	}

	if leftOver {
		return false, nil // the XML was there before this send, so it stays
	}

	if _, err := os.Stat(out); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	remove, err := confirmDelete("remove the prepared "+filepath.Base(out)+"?", yes)
	if err != nil && !errors.Is(err, errNoTerminal) {
		return false, err
	}

	if !remove {
		w.printf("%s kept the prepared %s; ryczalt check warns about it until it is removed\n",
			tag(w, cyan, "INFO"), filepath.Base(out))
		return false, w.flush()
	}

	rmErr := os.Remove(out)
	if rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
		w.printf("%s %v; delete it by hand, or it counts as an issued invoice\n", tag(w, yellow, "WARN"), rmErr)
		return false, w.flush()
	}

	if rmErr == nil {
		w.printf("%s not sent: removed the prepared %s; ryczalt send writes it again\n", tag(w, cyan, "INFO"), filepath.Base(out))
		return false, w.flush()
	}

	return false, nil
}

// uploadBlockers says what stops an upload of the archive to R2: the session
// keys left in clear text in it, one line each. The error says the archive could
// not be checked, and then nothing is known about keys.
func uploadBlockers(c config.Config) ([]string, error) {
	keys, err := archive.SessionKeys(c.Archive)
	if err != nil {
		return nil, fmt.Errorf("the archive could not be checked for session keys: %w", err)
	}

	return keys, nil
}

// uploadAfterSend pushes the archive to R2 once an invoice is sent. It does
// nothing without a bucket. It skips the upload with a warning when the archive
// holds a session key in clear text or cannot be checked.
func uploadAfterSend(c config.Config, w *report) error {
	if c.R2.Bucket == "" {
		return nil
	}

	blockers, err := uploadBlockers(c)
	if err != nil {
		blockers = []string{err.Error()}
	}

	if len(blockers) > 0 {
		for _, b := range blockers {
			w.println(tag(w, yellow, "WARN"), "not uploading to R2:", b)
		}

		return w.flush()
	}

	if err := syncToR2(c, syncOpts{}); err != nil {
		return fmt.Errorf("the invoice was sent and its receipt saved; only the copy to R2 failed, "+
			"and ryczalt sync repeats it: %w", err)
	}

	return nil
}

// cmdSend sends a month's invoice to KSeF through ksef-cli: ksef convert
// --send on the invoice.json, saving the FA(3) as ksef-NUMBER.xml and its
// receipt (UPO) beside it. ksef asks before it sends.
func cmdSend(args []string) error {
	flags, cfgFlag := commandFlags("send")
	yes := yesFlag(flags)
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: ryczalt send [-c CONFIG] [--yes|-y] [MONTH]\n"+
			"MONTH is the month of work; by default the one invoice not yet in KSeF.")
	}

	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return usagef("too many arguments")
	}

	c, err := loadConfig(*cfgFlag)
	if err != nil {
		return err
	}

	job, err := prepareSend(c, flags.Arg(0), flags.NArg() == 1)
	if err != nil {
		return err
	}

	w := newReport(os.Stderr)
	printSendNotices(w, job)
	if err := w.flush(); err != nil {
		return err
	}

	if err := runKsefSend(c, ksefSendArgs(job.inv, job.rate, job.src, job.out)); err != nil {
		return err
	}

	sent, err := settleSend(w, job.out, job.upo, job.leftOver, *yes)
	if !sent {
		return err
	}

	return uploadAfterSend(c, w)
}
