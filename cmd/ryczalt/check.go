package main

import (
	"fmt"
	"os"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
)

// cmdCheck prints what the archive needs, then runs ksef selfcheck when ksef-cli
// is installed. It returns errFailed on a warning or a failed selfcheck.
func cmdCheck(args []string) error {
	flags, cfgFlag := commandFlags("check")
	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}
	if flags.NArg() > 0 {
		return usageErr("check", "check takes no arguments, got %q", flags.Args())
	}

	b, err := openBooks(*cfgFlag)
	if err != nil {
		return err
	}

	if err := b.readAll(); err != nil {
		return err
	}

	b.found = append(b.found, archive.CheckInvoices(b.invs)...)

	w := newReport(os.Stdout)
	warned := printCheck(w, b)

	if err := w.flush(); err != nil {
		return err
	}

	if err := ksefSelfcheck(b.c); err != nil {
		return err
	}

	if warned {
		return errFailed
	}

	return nil
}

// printCheck writes the counts and every finding, and says whether any finding is more than a note.
func printCheck(w *report, b *books) (warned bool) {
	w.println(paint(w, bold, "ryczalt check"))
	counts := fmt.Sprintf("%s | %d invoices | %d payments", b.c.Archive, len(b.invs), len(b.pays))
	w.println(paint(w, dim, counts))
	w.println()

	warned = len(b.found) > 0 && printFindings(w, b.found, finding.Warn, finding.Check, finding.Info)
	if len(b.found) == 0 {
		w.println(tag(w, green, "OK"), "nothing to report")
	}

	return warned
}
