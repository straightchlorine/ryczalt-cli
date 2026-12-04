package payments

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	root := t.TempDir()
	p := func(id, on, period, kind string, g int64) Payment {
		return Payment{ID: id, PaidOn: day(t, on), Period: day(t, period+"-01"), Kind: kind, Grosze: g}
	}

	if _, err := appendYear(root, []Payment{p("a", "2026-11-18", "2026-10", "social", 42086), p("b", "2026-11-18", "2026-10", "health", 83058)}); err != nil {
		t.Fatal(err)
	}

	if _, err := appendYear(root, []Payment{p("c", "2026-11-20", "2026-10", "ryczalt", 175800)}); err != nil {
		t.Fatal(err)
	}

	// a void row cancels payment c
	if _, err := appendYear(root, []Payment{{ID: "d", PaidOn: day(t, "2026-11-21"), Period: day(t, "2026-10-01"), Kind: "void", Voids: "c"}}); err != nil {
		t.Fatal(err)
	}

	// paid in 2027, so it goes to the 2027 file
	if _, err := appendYear(root, []Payment{p("e", "2027-01-20", "2026-12", "social", 42086)}); err != nil {
		t.Fatal(err)
	}

	ps, warns, err := read(root)
	if err != nil || len(warns) > 0 {
		t.Fatal(err, warns)
	}

	var ids []string
	for _, x := range ps {
		ids = append(ids, x.ID)
	}

	if strings.Join(ids, ",") != "a,b,e" {
		t.Errorf("got %v, want a,b,e", ids)
	}
	if sum, last, ok := PaidFor(ps, day(t, "2026-10-01"), "health"); !ok || sum != 83058 || last != day(t, "2026-11-18") {
		t.Errorf("PaidFor: %d %v %v", sum, last, ok)
	}
	if _, _, ok := PaidFor(ps, day(t, "2026-10-01"), "ryczalt"); ok {
		t.Error("the voided ryczalt payment still counts")
	}

	files, _ := filepath.Glob(filepath.Join(root, "*", "payments.*.csv"))
	if len(files) != 2 {
		t.Errorf("want one file per year paid, got %v", files)
	}
	if st, _ := os.Stat(files[0]); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
}

func TestReadProblems(t *testing.T) {
	const head = paymentsHeader + "\n"
	cases := map[string]struct{ body, want string }{
		"bad amount":  {head + "x,2026-11-18,2026-10,social,-5,\n", `amount "-5" is not like 1758 or 830.58`},
		"exponent":    {head + "x,2026-11-18,2026-10,social,1e3,\n", `amount "1e3" is not like`},
		"fraction":    {head + "x,2026-11-18,2026-10,social,1/3,\n", `amount "1/3" is not like`},
		"huge":        {head + "x,2026-11-18,2026-10,social,1e30,\n", `amount "1e30" is not like`},
		"bad kind":    {head + "x,2026-11-18,2026-10,vat,5,\n", `kind "vat"`},
		"bad date":    {head + "x,18.11.2026,2026-10,social,5,\n", "needs an id, a paid_on date"},
		"wrong head":  {"id,date\n", "first line must be"},
		"short field": {head + "x,2026-11-18\n", "wrong number of fields"},
	}

	// a damaged file is left out with a warning; the other files still count
	for name, c := range cases {
		root := writeArchive(t, map[string]string{"2026/payments.box.csv": c.body,
			"2026/payments.other.csv": head + "y,2026-11-18,2026-10,social,5,\n"})
		ps, warns, err := read(root)
		if err != nil || len(ps) != 1 || len(warns) != 1 || !strings.Contains(warns[0], c.want) {
			t.Errorf("%s: got %d payments, %q, %v; want a warning with %q", name, len(ps), warns, err, c.want)
		}
	}

	// a Syncthing conflict copy and a duplicate id are warnings, not silent
	root := writeArchive(t, map[string]string{
		"2026/payments.a.csv": head + "x,2026-11-18,2026-10,social,5,\n",
		"2026/payments.b.csv": head + "x,2026-11-18,2026-10,social,5,\n",
		"2026/payments.a.sync-conflict-20261118-120000-ABCDEFG.csv": head,
	})

	ps, warns, err := read(root)
	if err != nil || len(ps) != 1 || len(warns) != 2 {
		t.Errorf("got %d payments, warnings %q, %v", len(ps), warns, err)
	}
}

// A ledger amount of 0 or 0.00 is read, as 0 grosze, so that a file with one
// stays readable; it is neither a warning nor a refusal.
func TestReadZeroAmount(t *testing.T) {
	root := writeArchive(t, map[string]string{"2026/payments.box.csv": paymentsHeader + "\n" +
		"a,2026-11-18,2026-10,social,0,\n" +
		"b,2026-11-18,2026-10,health,0.00,\n"})

	ps, warns, err := read(root)
	if err != nil || len(warns) != 0 || len(ps) != 2 {
		t.Fatalf("got %d payments, %q, %v", len(ps), warns, err)
	}

	for _, p := range ps {
		if p.Grosze != 0 {
			t.Errorf("%s: %d grosze, want 0", p.ID, p.Grosze)
		}
	}
}

func TestAppendAfterOpenLastLine(t *testing.T) {
	root := writeArchive(t, map[string]string{"2026/payments.box.csv": paymentsHeader + "\na,2026-11-18,2026-10,social,420.86,"})
	host, _ := os.Hostname()
	if err := os.Rename(filepath.Join(root, "2026", "payments.box.csv"), filepath.Join(root, "2026", "payments."+safeHost(host)+".csv")); err != nil {
		t.Fatal(err)
	}

	if _, err := appendYear(root, []Payment{{ID: "b", PaidOn: day(t, "2026-11-18"), Period: day(t, "2026-10-01"), Kind: "health", Grosze: 83058}}); err != nil {
		t.Fatal(err)
	}

	ps, warns, err := read(root)
	if err != nil || len(warns) > 0 || len(ps) != 2 {
		t.Errorf("got %d payments, %q, %v", len(ps), warns, err)
	}
}

// One transfer recorded on two machines has two ids: it counts once, with a
// warning that names both rows. The same amount twice in one file is two transfers.
func TestReadSameTransferOnTwoMachines(t *testing.T) {
	const head = paymentsHeader + "\n"
	root := writeArchive(t, map[string]string{
		"2026/payments.box.csv":    head + "a1,2026-11-18,2026-10,social,420.86,\nb1,2026-11-18,2026-10,health,830.58,\n",
		"2026/payments.laptop.csv": head + "a2,2026-11-18,2026-10,social,420.86,\nb2,2026-11-19,2026-10,health,830.58,\n",
	})

	ps, warns, err := read(root)
	if err != nil || len(ps) != 3 {
		t.Fatalf("got %d payments, %v, %v; want the social one counted once", len(ps), warns, err)
	}

	if sum, _, _ := PaidFor(ps, day(t, "2026-10-01"), "social"); sum != 42086 {
		t.Errorf("social counted %d, want 42086", sum)
	}

	if len(warns) != 1 {
		t.Fatalf("warnings %q", warns)
	}
	for _, want := range []string{"a1", "2026/payments.box.csv", "a2", "2026/payments.laptop.csv", "void"} {
		if !strings.Contains(warns[0], want) {
			t.Errorf("warning lacks %q: %s", want, warns[0])
		}
	}

	same := writeArchive(t, map[string]string{
		"2026/payments.box.csv": head + "a1,2026-11-18,2026-10,social,420.86,\na2,2026-11-18,2026-10,social,420.86,\n",
	})
	if ps, warns, _ := read(same); len(ps) != 2 || len(warns) != 0 {
		t.Errorf("two rows of one file: %d payments, %q", len(ps), warns)
	}
}

// A run that crosses New Year writes two files; both are tried before the
// first is written, so a second that cannot be written leaves the first alone.
func TestRecordTriesEveryFileFirst(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}

	root := t.TempDir()
	locked := filepath.Join(root, "2027")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	rows := []Payment{
		{ID: "a", PaidOn: day(t, "2026-12-20"), Period: day(t, "2026-11-01"), Kind: "social", Grosze: 1},
		{ID: "b", PaidOn: day(t, "2027-01-20"), Period: day(t, "2026-12-01"), Kind: "social", Grosze: 1},
	}

	if _, err := Record(root, rows); err == nil {
		t.Error("want a refusal for the locked 2027 directory")
	} else if strings.Contains(err.Error(), ".probe") || !strings.Contains(err.Error(), filepath.Join("2027", "payments.")) {
		t.Errorf("the error should name the ledger file: %v", err)
	}

	if files, _ := filepath.Glob(filepath.Join(root, "*", "payments.*.csv")); len(files) != 0 {
		t.Errorf("a file was written: %v", files)
	}

	// the check made the 2026 folder for its probe and removed it again
	if _, err := os.Stat(filepath.Join(root, "2026")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the probe left the 2026 folder behind: %v", err)
	}

	if err := os.Chmod(locked, 0o700); err != nil {
		t.Fatal(err)
	}

	files, err := Record(root, rows)
	if err != nil || len(files) != 2 || filepath.Dir(files[0]) != "2026" || filepath.Dir(files[1]) != "2027" {
		t.Errorf("writable directories: %v, %v", files, err)
	}
}

// Rows paid in two years go to two files, returned in the order in which each
// year first appears. Rows of one year stay together when another year's row
// comes between them.
func TestRecordOneFilePerYear(t *testing.T) {
	root := t.TempDir()
	row := func(id, on string) Payment {
		return Payment{ID: id, PaidOn: day(t, on), Period: day(t, "2026-11-01"), Kind: "social", Grosze: 1}
	}

	files, err := Record(root, []Payment{row("a", "2026-12-21"), row("b", "2027-01-20"), row("c", "2026-12-22")})
	if err != nil || len(files) != 2 || filepath.Dir(files[0]) != "2026" || filepath.Dir(files[1]) != "2027" {
		t.Fatalf("files %v, %v", files, err)
	}

	cases := map[string]string{files[0]: "a,c", files[1]: "b"}

	for rel, want := range cases {
		ps, err := readPaymentsFile(filepath.Join(root, rel), rel)
		var ids []string
		for _, p := range ps {
			ids = append(ids, p.ID)
		}

		if err != nil || strings.Join(ids, ",") != want {
			t.Errorf("%s holds %v, %v; want %s", rel, ids, err, want)
		}
	}

	if files, err := Record(root, nil); err != nil || files != nil {
		t.Errorf("no rows: %v, %v", files, err)
	}
}

// An existing file with no byte in it gets the header, as a missing one does.
func TestAppendToEmptyFile(t *testing.T) {
	root := t.TempDir()
	rel := paymentsRel(day(t, "2026-11-18"))
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, rel), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	row := Payment{ID: "a", PaidOn: day(t, "2026-11-18"), Period: day(t, "2026-10-01"), Kind: "social", Grosze: 42086}
	if _, err := appendYear(root, []Payment{row}); err != nil {
		t.Fatal(err)
	}

	ps, warns, err := read(root)
	if err != nil || len(warns) > 0 || len(ps) != 1 || ps[0].Grosze != 42086 {
		t.Errorf("got %v, %q, %v", ps, warns, err)
	}
}

// A write that fails part-way leaves the file as it was: a file the call made
// is removed, one that was there is cut back to its old length.
func TestAppendFailureUndoesTheWrite(t *testing.T) {
	row := Payment{ID: "a", PaidOn: day(t, "2026-11-18"), Period: day(t, "2026-10-01"), Kind: "social", Grosze: 42086}

	if root, limit := os.Getenv(childRootEnv), os.Getenv(childLimitEnv); root != "" {
		appendUnderLimitAndExit(root, limit, row)
	}

	root := t.TempDir()
	rel := paymentsRel(row.PaidOn)

	// the header alone is longer than 10 bytes
	appendMustFailUnderLimit(t, root, 10)

	if _, err := os.Stat(filepath.Join(root, rel)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file made by the failed call is still there: %v", err)
	}

	// an old file may grow by 10 bytes over its length, and the row is longer
	body := paymentsHeader + "\n"
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	appendMustFailUnderLimit(t, root, uint64(len(body))+10)

	if got, _ := os.ReadFile(filepath.Join(root, rel)); string(got) != body {
		t.Errorf("the file is %q, want %q", got, body)
	}
}

const (
	childRootEnv  = "RYCZALT_TEST_APPEND_ROOT"
	childLimitEnv = "RYCZALT_TEST_APPEND_LIMIT"
)

// appendMustFailUnderLimit runs this test binary again as a child with a file
// size limit, so that the limit does not apply to the test process itself. It
// fails the test unless the child saw the append fail.
func appendMustFailUnderLimit(t *testing.T, root string, limit uint64) {
	t.Helper()

	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{}); err != nil {
		t.Skip(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestAppendFailureUndoesTheWrite$")
	cmd.Env = append(os.Environ(), childRootEnv+"="+root, childLimitEnv+"="+strconv.FormatUint(limit, 10))

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the child did not see the append fail (limit %d): %v\n%s", limit, err, out)
	}
}

// appendUnderLimitAndExit is the child side: it lowers the limit, appends the
// row and exits with 0 when the append failed, 3 when it did not and 4 when the
// limit could not be read or set.
func appendUnderLimitAndExit(root, limit string, row Payment) {
	n, err := strconv.ParseUint(limit, 10, 64)
	if err != nil {
		fmt.Println(err)
		os.Exit(4)
	}

	// a write past the limit must fail with an error, not kill the process
	signal.Ignore(syscall.SIGXFSZ)

	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		fmt.Println(err)
		os.Exit(4)
	}

	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: n, Max: old.Max}); err != nil {
		fmt.Println(err)
		os.Exit(4)
	}

	if _, err := appendYear(root, []Payment{row}); err == nil {
		fmt.Println("the append succeeded")
		os.Exit(3)
	}

	os.Exit(0)
}

// With the same transfer twice in one file and once in another, two rows
// count whichever file is read first: the most any one file holds.
func TestMergeCountsTheLargestFile(t *testing.T) {
	const head = paymentsHeader + "\n"
	one := "a1,2026-11-18,2026-10,social,100.00,\n"
	two := "b1,2026-11-18,2026-10,social,100.00,\nb2,2026-11-18,2026-10,social,100.00,\n"

	cases := map[string]map[string]string{
		"the single row first": {"2026/payments.a.csv": head + one, "2026/payments.b.csv": head + two},
		"the double row first": {"2026/payments.a.csv": head + two, "2026/payments.b.csv": head + one},
	}

	for name, files := range cases {
		ps, warns, err := read(writeArchive(t, files))
		sum, _, _ := PaidFor(ps, day(t, "2026-10-01"), "social")

		// two transfers of 100.00 are 200.00; the third row is the other machine's copy
		if err != nil || sum != 20000 || len(ps) != 2 || len(warns) != 1 {
			t.Errorf("%s: %d grosze in %d rows, %q, %v", name, sum, len(ps), warns, err)
		}
	}
}

func TestPaidForSeparatesYears(t *testing.T) {
	ps := []Payment{{ID: "a", PaidOn: day(t, "2026-01-20"), Period: day(t, "2025-12-01"), Kind: "social", Grosze: 45618}}

	if sum, _, ok := PaidFor(ps, day(t, "2026-12-01"), "social"); ok || sum != 0 {
		t.Errorf("December 2026 counted a payment for December 2025: %d %v", sum, ok)
	}

	if sum, _, ok := PaidFor(ps, day(t, "2025-12-01"), "social"); !ok || sum != 45618 {
		t.Errorf("December 2025: %d %v, want 45618", sum, ok)
	}
}

func TestCheckKind(t *testing.T) {
	if err := CheckKind("health"); err != nil {
		t.Error(err)
	}

	if err := CheckKind("void"); err == nil {
		t.Error("void is not a kind of payment")
	}

	if err := CheckKind("void", Void); err != nil {
		t.Error(err)
	}

	err := CheckKind("vat", "zus")
	if err == nil || err.Error() != `kind "vat" is not one of social, health, fpfs, ryczalt, zus` {
		t.Errorf("got %v", err)
	}
}

func TestMergePayments(t *testing.T) {
	row := func(id, source, on, kind string, g int64) Payment {
		return Payment{ID: id, source: source, PaidOn: day(t, on), Period: day(t, "2026-10-01"), Kind: kind, Grosze: g}
	}
	void := Payment{ID: "v", source: "a.csv", PaidOn: day(t, "2026-11-21"), Period: day(t, "2026-10-01"), Kind: "void", Voids: "gone"}
	all := []Payment{
		row("late", "a.csv", "2026-11-20", "social", 100),
		row("gone", "a.csv", "2026-11-10", "health", 200),
		void,
		row("early", "a.csv", "2026-11-05", "ryczalt", 300),
		row("twin1", "a.csv", "2026-11-18", "health", 400),
		row("twin2", "b.csv", "2026-11-18", "health", 400),
		row("early", "b.csv", "2026-11-05", "ryczalt", 300),
	}

	out, leftOut, warns := mergePayments(all, []string{"first"})

	var ids []string
	for _, p := range out {
		ids = append(ids, p.ID)
	}

	if got := strings.Join(ids, ","); got != "early,twin1,late" {
		t.Errorf("counted %s, want early,twin1,late, by the day paid", got)
	}
	if len(leftOut) != 1 || leftOut[0].ID != "twin2" {
		t.Errorf("left out %+v, want twin2 alone", leftOut)
	}

	if len(warns) != 3 || warns[0] != "first" ||
		warns[1] != "payment id early is in both a.csv and b.csv; counted once" ||
		!strings.Contains(warns[2], "payment twin1 (a.csv) and twin2 (b.csv) have the same month, kind, amount and date") {
		t.Errorf("warnings %q", warns)
	}
}

// read is Load as most tests want it: the payments that count and the warnings.
func read(root string) ([]Payment, []string, error) {
	l, err := Load(root)
	return l.Payments, l.Warnings, err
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

// writeArchive writes files, by path relative to a new archive folder, and
// returns the folder.
func writeArchive(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

// A bad row is reported by its line in the file, blank lines counted.
func TestReadLineNumber(t *testing.T) {
	body := paymentsHeader + "\n\na,2026-11-18,2026-10,social,5,\n\nb,2026-11-18,2026-10,vat,5,\n"
	_, warns, err := read(writeArchive(t, map[string]string{"2026/payments.box.csv": body}))
	if err != nil || len(warns) != 1 || !strings.Contains(warns[0], "payments.box.csv line 5: ") {
		t.Errorf("got %q, %v", warns, err)
	}
}

// Two rows with one id and different content say so; the first one counts.
// A void row whose target no file holds is a warning too.
func TestReadRepeatedIDAndUnknownVoid(t *testing.T) {
	const head = paymentsHeader + "\n"
	root := writeArchive(t, map[string]string{
		"2026/payments.a.csv": head + "x,2026-11-18,2026-10,social,5,\n",
		"2026/payments.b.csv": head + "x,2026-11-18,2026-10,social,500,\nv,2026-11-19,2026-10,void,,typo\n",
	})

	ps, warns, err := read(root)
	if err != nil || len(ps) != 1 || ps[0].source != filepath.Join("2026", "payments.a.csv") {
		t.Fatalf("got %+v, %v", ps, err)
	}

	want := []string{
		"payment id x is in both " + filepath.Join("2026", "payments.a.csv") + " and " +
			filepath.Join("2026", "payments.b.csv") + " with different rows",
		`cancels payment "typo", which no payments file holds`,
	}
	if len(warns) != len(want) {
		t.Fatalf("warnings %q", warns)
	}

	for i, w := range want {
		if !strings.Contains(warns[i], w) {
			t.Errorf("warning %d: %q, want %q", i, warns[i], w)
		}
	}
}

// Record writes nothing when one of the rows would make the file unreadable.
func TestRecordRefusesBadRows(t *testing.T) {
	good := Payment{ID: "a", PaidOn: day(t, "2026-11-18"), Period: day(t, "2026-10-01"), Kind: "social", Grosze: 1}
	cases := map[string]func(p *Payment){
		"no id":           func(p *Payment) { p.ID = "" },
		"negative amount": func(p *Payment) { p.Grosze = -5 },
		"no kind":         func(p *Payment) { p.Kind = "" },
		"void of nothing": func(p *Payment) { p.Kind, p.Grosze = Void, 0 },
	}

	for name, spoil := range cases {
		root := t.TempDir()
		bad := good
		bad.ID = "b"
		spoil(&bad)

		if _, err := Record(root, []Payment{good, bad}); err == nil {
			t.Errorf("%s: recorded", name)
		}

		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("%s: wrote %v", name, entries)
		}
	}
}

func TestVoidRows(t *testing.T) {
	today := day(t, "2026-11-25")
	all := []Payment{
		{ID: "a", PaidOn: day(t, "2026-11-18"), Period: day(t, "2026-10-01"), Kind: "social", Grosze: 1},
		{ID: "b", PaidOn: day(t, "2026-11-19"), Period: day(t, "2026-09-01"), Kind: "health", Grosze: 2},
	}

	rows, err := VoidRows(all, []string{"b", "a"}, today)
	if err != nil {
		t.Fatal(err)
	}

	want := []Payment{
		{PaidOn: today, Period: day(t, "2026-09-01"), Kind: "void", Voids: "b"},
		{PaidOn: today, Period: day(t, "2026-10-01"), Kind: "void", Voids: "a"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("got %+v, want %+v", rows, want)
	}

	if rows, err := VoidRows(all, []string{"a", "b", "a"}, today); err != nil || len(rows) != 2 {
		t.Errorf("an id given twice: %v, %v", rows, err)
	}

	if _, err := VoidRows(all, []string{"a", "zz"}, today); err == nil || err.Error() != "no payment zz (or it is voided already)" {
		t.Errorf("an unknown id: %v", err)
	}
}
