package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// confTemplate is what init writes; ryczalt.conf.example is the same text
// (a test keeps them equal). %[1]s is the archive, %[2]s the NIP.
const confTemplate = `# ryczalt configuration. Values follow shell rules: quotes are optional,
# " #" starts a comment. Unknown keys are errors, so a typo is reported
# instead of ignored.

# Folder holding one YYYY-MM folder per month of invoices.
archive=%[1]s

[tax]   # podatek
# Your NIP. Invoices in the archive issued by anyone else (e.g. purchase
# invoices pulled from KSeF) are not revenue and are skipped.
nip=%[2]s

# The setup this tool handles. Anything else is refused.
form=ryczalt
payment=monthly
vat_status=exempt

# Ryczałt rate in percent for your services (art. 12 ustawy o
# zryczałtowanym podatku): 12 for most software work, 8.5 for other IT
# services. Check it against your PKWiU code.
rate=12

# First month of the business (YYYY-MM).
business_start=

# Suspension: the first and the last month the business is suspended in
# full (YYYY-MM); no ZUS and no invoices are expected then. Leave
# suspended_until blank for "until further notice".
# suspended_from=
# suspended_until=

# When revenue arises; ask your accountant, the tool does not decide:
#   period_end  last day of the settlement period agreed in the contract
#               (art. 14 ust. 1e ustawy o PIT), e.g. a monthly retainer
#   service     the day the service is done, unless the invoice is issued
#               earlier (art. 14 ust. 1c); payments are not recorded
revenue_basis=

[zus]
# Last month of ulga na start and of preferential contributions (YYYY-MM),
# as PUE ZUS shows them. Leave blank if you never had one.
ulga_until=
preferential_until=

# yes if you pay the voluntary sickness insurance (ubezpieczenie
# chorobowe), no if you pay only the obligatory contributions.
chorobowa=

[client]   # kontrahent
# Days the client has to pay, counted from the day after the invoice is
# issued. A deadline on a weekend or holiday moves to the next working
# day (KC art. 115, BGB § 193).
payment_days=7

# Whose holidays move that deadline, by the law the contract is under:
# PL for Polish law, DE-<state> for German law (the client's state, e.g.
# DE-BY for Bavaria).
# Add the days only the client's town keeps, e.g. DE-BY +08-15 for Munich.
calendar=

[ksef]   # how ryczalt send and check reach ksef-cli; both optional
# bin=ksef                      # the ksef-cli binary, default: ksef on PATH
# config=~/.config/ksef.conf    # passed as KSEF_CONFIG, default: ksef-cli's own

[r2]   # optional off-site copy pushed by ryczalt sync (and after send)
# bucket=                       # an S3 bucket, e.g. on Cloudflare R2
# profile=                      # the aws CLI profile with its credentials
# endpoint=                     # e.g. https://<account>.r2.cloudflarestorage.com

[jpk]   # only for ryczalt ewid --jpk, the JPK_EWP file sent after the year
# first_name=
# surname=
# birth_date=                   # YYYY-MM-DD
# tax_office=                   # kod urzędu skarbowego, 4 digits, e.g. 1471
# email=                        # optional
`

const initUsage = "usage: ryczalt init [-c CONFIG] [ARCHIVE]"

// cmdInit writes a starter config and never overwrites an existing one.
// The NIP comes from ksef-cli when it is installed and has one.
func cmdInit(args []string) error {
	flags, cfgFlag := commandFlags("init")
	flags.Usage = func() { fmt.Fprintln(os.Stderr, initUsage) }

	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}

	archive := "~/invoices"
	switch flags.NArg() {
	case 0:
	case 1:
		archive = flags.Arg(0)
	default:
		return usagef("%s", initUsage)
	}

	if strings.ContainsFunc(archive, unicode.IsControl) {
		return usagef("archive %q has a control character in it; give a plain path", archive)
	}

	full, err := config.ExpandHome(archive)
	if err != nil {
		return usagef("archive %q cannot be expanded: the home directory is unknown; give the full path", archive)
	}

	if !filepath.IsAbs(full) {
		return usagef("archive %q must be an absolute path or start with ~/", archive)
	}

	path, err := configPath(*cfgFlag)
	if err != nil {
		return err
	}

	// ksef-cli is not started for a config that is refused anyway
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists, leaving it alone", path)
	}

	nip, nipFrom := findNIP()

	text, err := confText(archive, nip)
	if err != nil {
		return err
	}

	// the file is created last, so an init that stops earlier leaves nothing
	// that blocks the next one
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	err = createNew(path, 0o600, func(f *os.File) error {
		_, err := f.WriteString(text)
		return err
	})
	if err != nil {
		return err
	}

	return printInit(path, nip, nipFrom)
}

// findNIP is the NIP that ksef-cli has, and where it has it from; both are
// empty when ksef-cli is not installed or has no valid one.
func findNIP() (nip, from string) {
	settings := ksefSettings(config.Config{})
	nip = settings["nip"]
	if !config.ValidNIP(nip) {
		return "", ""
	}

	return nip, settings["config"]
}

// confText is the starter config for archive and nip. The config reader has
// no escapes, so a path with both kinds of quote cannot be written, nor one
// with a control character (cmdInit refuses it earlier).
func confText(archive, nip string) (string, error) {
	if strings.ContainsAny(archive, " \t#\"'") {
		q := "'"
		if strings.Contains(archive, q) {
			q = "\""
		}

		if strings.Contains(archive, q) {
			return "", usagef(
				"archive %q has both ' and \" in it; the config cannot hold that, so rename the folder",
				archive,
			)
		}

		archive = q + archive + q // the value is read the way the shell would
	}

	return fmt.Sprintf(confTemplate, archive, nip), nil
}

// printInit says what init wrote and what is left to fill in; nipFrom is
// where the NIP came from, "" when there is none.
func printInit(path, nip, nipFrom string) error {
	out := newReport(os.Stdout)
	out.printf("%s wrote %s\n", tag(out, green, "OK"), path)

	todo := []string{
		"tax.business_start", "tax.revenue_basis", "zus.chorobowa", "client.calendar",
		"zus.ulga_until and zus.preferential_until, if you had them",
	}

	switch {
	case nip != "" && nipFrom != "":
		out.printf("%s nip taken from ksef-cli's %s\n", tag(out, cyan, "INFO"), nipFrom)
	case nip != "":
		out.printf("%s nip taken from ksef-cli\n", tag(out, cyan, "INFO"))
	default:
		todo = append([]string{"tax.nip"}, todo...)
	}

	out.println("  fill in, then run ryczalt status:")
	for _, t := range todo {
		out.println("  -", t)
	}

	return out.flush()
}
