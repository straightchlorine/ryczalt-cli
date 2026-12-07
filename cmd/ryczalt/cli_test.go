package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// TestMain drops from PATH every directory that holds a ksef binary, so check
// does not run an installed ksef-cli, which logs in to KSeF. A test that wants
// one sets bin= in [ksef].
func TestMain(m *testing.M) {
	var dirs []string
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if _, err := os.Stat(filepath.Join(d, "ksef")); err != nil {
			dirs = append(dirs, d)
		}
	}

	if err := os.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator))); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

// fakeTool writes an executable shell script and returns its path.
func fakeTool(t *testing.T, name, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeKsef is a ksef-cli whose config command prints $CONFIG_OUT, or env=test
// when that is not set, and exits with $CONFIG_EXIT (default 0); body is what
// any other command does.
func fakeKsef(t *testing.T, body string) string {
	t.Helper()
	return fakeTool(t, "ksef", `if [ "$1" = config ]; then
printf '%s' "${CONFIG_OUT-env=test}"
exit "${CONFIG_EXIT:-0}"
fi
`+body)
}

// sendSetup is an archive with one draft and a ksef that writes the XML and
// then ends as $KSEF_EXIT says, without a receipt. It returns the config and
// the month folder.
func sendSetup(t *testing.T) (cfg, dir string) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	faFile := filepath.Join(t.TempDir(), "fa.xml")
	mustWrite(t, faFile, []byte(archivetest.FA("INV-11", "2026-11-01", "2026-10-31")))
	t.Setenv("FA", faFile)

	ksef := fakeKsef(t, `for a; do out=$a; done
cat "$FA" > "$out"
exit "${KSEF_EXIT:-0}"
`)
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": draftTree("DEV-2026-10-001", "INV-11", septemberWork, octoberWork,
			"2026-10-01T", "2026-11-01T", `"currency":"EUR"`, `"currency":"PLN"`),
	})

	return writeConfig(t, root, "[ksef]\nbin="+ksef+"\n"), filepath.Join(root, "2026-11")
}

// run calls a command with stdout and stderr captured.
func run(t *testing.T, cmd func([]string) error, args ...string) (string, error) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}

	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = f, f
	err = cmd(args)
	os.Stdout, os.Stderr = stdout, stderr

	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(f.Name())
	return string(b), err
}

// The paid, void, status, check and rules commands end to end on a small archive.
func TestPaidVoidStatusCheckAndRules(t *testing.T) {
	fakeNBPFlat(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	files := map[string]string{}
	months := []string{"02", "03", "04"}
	for _, m := range months {
		start := "2026-" + m + "-01"
		files["2026-"+m+"/ksef-INV-"+m+".xml"] = archivetest.FA("INV-"+m, start, day(t, start).AddDate(0, 0, -1).Format("2006-01-02"))
		files["2026-"+m+"/ksef-INV-"+m+".upo.xml"] = archivetest.UPO([2]string{"INV-" + m, "K-" + m})
	}

	root := archivetest.WriteTree(t, files)
	cfg := writeConfig(t, root, "business_start=2025-06", "business_start=2026-01", "ulga_until=2025-12", "ulga_until=")

	// January and February paid on their deadlines, March's ZUS late
	out, err := run(t, cmdPaid, "-c", cfg, "--on-due", "2026-01..2026-02")
	if err != nil || strings.Count(out, "[  OK  ]") != 6 {
		t.Fatalf("paid range: %v\n%s", err, out)
	}

	if _, err := run(t, cmdPaid, "-c", cfg, "2026-03", "zus", "--on", "2026-04-22"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, cmdPaid, "-c", cfg, "2026-03", "zus"); err == nil || !strings.Contains(err.Error(), "nothing new to record") {
		t.Errorf("duplicate: %v", err)
	}

	if _, err := run(t, cmdPaid, "-c", cfg, "2026-03", "zus", "100"); err == nil {
		t.Error("an AMOUNT for zus as a whole must be refused")
	}
	if _, err := run(t, cmdPaid, "-c", cfg, "2026-02", "health", "10.50", "--on", "2026-03-25"); err != nil {
		t.Errorf("a further payment with an amount: %v", err)
	}

	// ZUS first, ryczalt later: a plain "paid MONTH" records only what is missing
	out, err = run(t, cmdPaid, "-c", cfg, "2026-03", "--on", "2026-04-24")
	if err != nil || !strings.Contains(out, "already recorded, left as is: 2026-03 social, 2026-03 health") ||
		strings.Count(out, "[  OK  ]") != 1 {
		t.Fatalf("paid after zus: %v\n%s", err, out)
	}

	cases := [][]string{
		{"2026-03", "ryczalt", "1e3"}, {"2026-03", "ryczalt", "0"},
		{"2026-03", "--on", "2099-01-01"}, {"2026-03", "--on", "2026-02-27"},
	}
	for _, bad := range cases {
		var exit exitError
		if _, err := run(t, cmdPaid, append([]string{"-c", cfg}, bad...)...); !errors.As(err, &exit) || exit.code != 2 {
			t.Errorf("paid %v: want a usage error, got %v", bad, err)
		}
	}

	list, err := run(t, cmdPaid, "-c", cfg, "--list", "2026")
	if err != nil || strings.Count(list, "\n") != 11 { // header and 10 payments
		t.Fatalf("list: %v\n%s", err, list)
	}

	var extra string
	for _, l := range strings.Split(list, "\n") {
		if strings.Contains(l, "10.50") {
			extra = strings.Fields(l)[0]
		}
	}

	if out, err := run(t, cmdVoid, "-c", cfg, extra); err != nil || !strings.Contains(out, "voided "+extra) {
		t.Errorf("void: %v %s", err, out)
	}
	if _, err := run(t, cmdVoid, "-c", cfg, extra); err == nil {
		t.Error("voiding twice must fail")
	}

	status, err := run(t, cmdStatus, "-c", cfg, "--today", "2026-05-18")
	if !errors.Is(err, errFailed) {
		t.Errorf("April has no invoice after 15 May: want errFailed, got %v", err)
	}

	wants := []string{
		"2026-01  INV-02", "[  OK  ]",
		"2026-03  INV-04     13 332.00     1 600  456.18  498.35  Mon 2026-04-20  [ WARN ] late, 2026-04-24",
		"2026-04  -                  -       n/a  456.18  498.35  Wed 2026-05-20  [ FAIL ] no invoice; due by 2026-05-15",
		"Next payment  Wed 2026-05-20, for 2026-04",
	}
	for _, want := range wants {
		if !strings.Contains(status, want) {
			t.Errorf("status lacks %q:\n%s", want, status)
		}
	}

	check, err := run(t, cmdCheck, "-c", cfg)
	if err != nil || !strings.Contains(check, "3 invoices | 9 payments") || !strings.Contains(check, "INV-04: KSeF recorded it as Offline") {
		t.Errorf("check: %v\n%s", err, check)
	}

	if strings.Contains(check, "ksef selfcheck") {
		t.Errorf("check ran a ksef-cli from PATH:\n%s", check)
	}

	rules, err := run(t, cmdRules, "2026")
	if err != nil || !strings.Contains(rules, "social, preferential                     456.18  420.86 without chorobowa") {
		t.Errorf("rules: %v\n%s", err, rules)
	}

	var usage exitError
	if _, err := run(t, cmdRules, "26"); !errors.As(err, &usage) || usage.code != 2 {
		t.Errorf("rules 26: want exit 2, got %v", err)
	}

	missing := writeConfig(t, "/nonexistent/archive")
	if _, err := run(t, cmdStatus, "-c", missing); !errors.As(err, &usage) || usage.code != 2 {
		t.Errorf("missing archive: want exit 2, got %v", err)
	}

	// a config that names another tax form exits 3
	bad := writeConfig(t, root, "form=ryczalt", "form=liniowy")
	var exit exitError
	if _, err := run(t, cmdStatus, "-c", bad); !errors.As(err, &exit) || exit.code != 3 {
		t.Errorf("unsupported setup: %v", err)
	}
}

// writeConfig writes validConfig to a ryczalt.conf in a new temporary folder and
// returns its path. The archive is root, and each old/new pair of replace is
// applied to the text. A last value without a partner is appended, for sections
// such as "[ksef]\nbin=...\n".
func writeConfig(t *testing.T, root string, replace ...string) string {
	t.Helper()

	var extra string
	if len(replace)%2 == 1 {
		replace, extra = replace[:len(replace)-1], replace[len(replace)-1]
	}

	conf := strings.NewReplacer(append([]string{"/srv/invoices", root}, replace...)...).Replace(validConfig) + extra
	path := filepath.Join(t.TempDir(), "ryczalt.conf")
	mustWrite(t, path, []byte(conf))

	return path
}

// draftTree is the Invoify template with each old/new pair of replace applied,
// the text of an invoice.json for archivetest.WriteTree.
func draftTree(replace ...string) string {
	return strings.NewReplacer(replace...).Replace(archivetest.InvoifyTemplate)
}

// withStdin makes the command under test read input from stdin, and find a
// terminal there or not, as terminal says.
func withStdin(t *testing.T, input string, terminal bool) {
	t.Helper()

	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}

	oldStdin, oldTerminal := os.Stdin, stdinIsTerminal
	os.Stdin, stdinIsTerminal = f, func() bool { return terminal }
	t.Cleanup(func() {
		os.Stdin, stdinIsTerminal = oldStdin, oldTerminal
		_ = f.Close()
	})
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// day parses a YYYY-MM-DD date.
func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

// validConfig is a ryczalt.conf that parses.
const validConfig = `archive=/srv/invoices
[tax]   # podatek
nip=5260250274
form=ryczalt
payment=monthly
vat_status=exempt
rate=12
business_start=2025-06
revenue_basis=period_end   # confirmed
[zus]
ulga_until=2025-12
preferential_until=2027-12
chorobowa=yes
[client]
payment_days=7
calendar=PL
`

// Every command main dispatches to is named in the usage text, and every
// command the usage text names is dispatched.
func TestCommandTableMatchesUsage(t *testing.T) {
	synopsis := regexp.MustCompile(`(?m)^(?:Usage:|      ) ryczalt (\w+)`)
	listed := map[string]bool{}
	for _, m := range synopsis.FindAllStringSubmatch(usage, -1) {
		listed[m[1]] = true
	}

	listing := regexp.MustCompile(`(?m)^  (\w+) {2,}\S`)
	for _, m := range listing.FindAllStringSubmatch(usage, -1) {
		listed[m[1]] = true
	}

	// help is dispatched by execute itself, as it reads the table
	table := map[string]bool{"help": true}
	for _, c := range commands {
		table[c.name] = true

		if !listed[c.name] {
			t.Errorf("%s is dispatched but not in the usage text", c.name)
		}
	}

	for name := range listed {
		if !table[name] {
			t.Errorf("%s is in the usage text but not dispatched", name)
		}
	}
}
