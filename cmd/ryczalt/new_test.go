package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// The period sentence of the template, and the one of a draft issued in November.
const (
	septemberWork = "from 01 September 2026 to 30 September 2026"
	octoberWork   = "from 01 October 2026 to 31 October 2026"
)

func TestNew(t *testing.T) {
	var calls []string
	fakeNBP(t, &calls) // its last table is 212/A of 2026-10-30, 4.3955
	root := archivetest.WriteTree(t, map[string]string{"2026-10/invoice.json": archivetest.InvoifyTemplate})
	cfg := writeConfig(t, root)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	// flags after the month work too
	if _, err := run(t, cmdNew, "-c", cfg, "2026-10", "--date", "2026-11-02"); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(root, "2026-11", "invoice.json"))
	if err != nil {
		t.Fatal(err)
	}

	var got struct {
		Sender  map[string]any
		Details map[string]any
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}

	d := got.Details
	item := d["items"].([]any)[0].(map[string]any)
	checks := map[string]any{
		"number":   d["invoiceNumber"] == "DEV-2026-11-001",
		"issued":   d["invoiceDate"] == "2026-11-02T00:00:00.000Z",
		"due":      d["dueDate"] == "2026-11-09T00:00:00.000Z", // payment_days=7 from Mon 2 Nov
		"rate":     item["description"] == "Amount in PLN calculated at the National Bank of Poland exchange rate on 30.10.2026: 14650.20 PLN",
		"period":   strings.HasPrefix(d["paymentTerms"].(string), "This invoice covers services rendered from 01 October 2026 to 31 October 2026.\nPayment"),
		"notes":    d["additionalNotes"] == "Phase 2 of the project.",
		"logo":     d["invoiceLogo"] == "data:image/png;base64,AAAA",
		"total":    string(must(json.Marshal(d["totalAmount"]))) == "3333",
		"sender":   got.Sender["name"] == "Seller",
		"rate day": len(calls) > 0 && calls[0] == "/eur/2026-10-20/2026-10-30/", // last business day before 31 Oct
	}

	for name, ok := range checks {
		if ok != true {
			t.Errorf("%s wrong:\n%s", name, b)
		}
	}

	if _, err := run(t, cmdNew, "-c", cfg, "--date", "2026-11-02", "2026-10"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second run: %v", err)
	}

	// issued Sun 1 Nov: the 7th day is Sun 8 Nov, so the deadline is Mon 9 Nov
	if err := os.Remove(filepath.Join(root, "2026-11", "invoice.json")); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, cmdNew, "-c", cfg, "--date", "2026-11-01", "2026-10"); err != nil {
		t.Fatal(err)
	}

	b, _ = os.ReadFile(filepath.Join(root, "2026-11", "invoice.json"))
	if !strings.Contains(string(b), `"dueDate":"2026-11-09T00:00:00.000Z"`) {
		t.Errorf("due date not moved past Sunday:\n%s", b)
	}

	if _, err := run(t, cmdNew, "-c", cfg, "--date", "2026-10-15", "2026-10"); err == nil || !strings.Contains(err.Error(), "before the work ends") {
		t.Errorf("issued mid-month: %v", err)
	}
}

// The template may hold its dates in the display form, such as "October 1, 2026".
// The new file holds them in the timestamp form.
func TestNewFromDisplayDates(t *testing.T) {
	var calls []string
	fakeNBP(t, &calls)

	tmpl := draftTree("2026-10-01T00:00:00.000Z", "October 1, 2026", "2026-10-08T00:00:00.000Z", "October 8, 2026")
	root := archivetest.WriteTree(t, map[string]string{"2026-10/invoice.json": tmpl})
	cfg := writeConfig(t, root)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	if _, err := run(t, cmdNew, "-c", cfg, "2026-10", "--date", "2026-11-02"); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(root, "2026-11", "invoice.json"))
	if err != nil {
		t.Fatal(err)
	}

	cases := []string{`"invoiceNumber":"DEV-2026-11-001"`, `"invoiceDate":"2026-11-02T00:00:00.000Z"`, `"dueDate":"2026-11-09T00:00:00.000Z"`}

	for _, want := range cases {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in:\n%s", want, b)
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestNewRefusesIssuedNumber(t *testing.T) {
	var calls []string
	fakeNBP(t, &calls)

	// October's invoice already sent as XML, its invoice.json moved away
	root := archivetest.WriteTree(t, map[string]string{
		"2026-09/invoice.json":             draftTree("DEV-2026-10-001", "DEV-2026-09-001", "2026-10-01T", "2026-09-01T"),
		"2026-10/ksef-DEV-2026-10-001.xml": archivetest.FA("DEV-2026-10-001", "2026-10-01", "2026-09-30"),
	})

	cfg := writeConfig(t, root)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	if _, err := run(t, cmdNew, "-c", cfg, "2026-09", "--date", "2026-10-01"); err == nil || !strings.Contains(err.Error(), "DEV-2026-10-001 already exists") {
		t.Errorf("got %v", err)
	}
}

// A draft is read as work for the month it was asked for. With a period sentence
// that holds when it is issued within three months of the work, and without one
// only when it is issued in the month after the work.
func TestNewIssueDateAgainstPeriodSentence(t *testing.T) {
	var calls []string
	fakeNBP(t, &calls)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	noSentence := draftTree(septemberWork, "for September")
	refused := `issue it within 3 months of the work`

	cases := []struct {
		name, template string
		args           []string
		number, end    string // the draft's number and the day its work ends; "" for no draft
		wantErr        string
	}{
		{
			name: "issued on the last day of the work", template: archivetest.InvoifyTemplate,
			args: []string{"--date", "2026-11-30", "2026-11"}, number: "DEV-2026-11-001", end: "2026-11-30",
		},
		{
			name: "issued two months after", template: archivetest.InvoifyTemplate,
			args: []string{"--date", "2026-12-01", "2026-10"}, number: "DEV-2026-12-001", end: "2026-10-31",
		},
		{
			name: "three months after", template: archivetest.InvoifyTemplate,
			args: []string{"--date", "2027-01-05", "2026-10"}, number: "DEV-2027-01-001", end: "2026-10-31",
		},
		{
			name: "four months after", template: archivetest.InvoifyTemplate,
			args: []string{"--date", "2027-02-02", "2026-10"}, wantErr: refused,
		},
		{
			name: "no sentence, the last day of the work", template: noSentence,
			args: []string{"--date", "2026-11-30", "2026-11"}, wantErr: refused,
		},
		{
			name: "no sentence, two months after", template: noSentence,
			args: []string{"--date", "2026-12-01", "2026-10"}, wantErr: refused,
		},
		{
			name: "no sentence, the month after", template: noSentence,
			args: []string{"--date", "2026-11-02", "2026-10"}, number: "DEV-2026-11-001", end: "2026-10-31",
		},
	}

	for _, c := range cases {
		root := archivetest.WriteTree(t, map[string]string{"2026-10/invoice.json": c.template})
		cfg := writeConfig(t, root)

		_, err := run(t, cmdNew, append([]string{"-c", cfg}, c.args...)...)
		invs, _, readErr := archive.Read(root, archivetest.NIP)
		if readErr != nil {
			t.Fatal(readErr)
		}

		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: got %v, want %q", c.name, err, c.wantErr)
			}

			if len(invs) != 1 {
				t.Errorf("%s: a refused draft must not be written, the archive has %d invoices", c.name, len(invs))
			}

			continue
		}

		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}

		i := slices.IndexFunc(invs, func(v archive.Invoice) bool { return v.Number == c.number })
		if i < 0 || invs[i].ServiceEnd.Format(time.DateOnly) != c.end {
			t.Errorf("%s: the archive reads %+v, want %s with the work ending %s", c.name, invs, c.number, c.end)
		}
	}
}

// With an archive that cannot be read, the check for a number already used
// cannot be made, so nothing is written.
func TestNewArchiveUnreadable(t *testing.T) {
	var calls []string
	fakeNBP(t, &calls)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	root := archivetest.WriteTree(t, map[string]string{
		"2026-08/invoice.json": archivetest.Invoify("DUP", "2026-08-05T00:00:00.000Z"),
		"2026-09/invoice.json": archivetest.Invoify("DUP", "2026-09-05T00:00:00.000Z"),
		"2026-10/invoice.json": archivetest.InvoifyTemplate,
	})

	cfg := writeConfig(t, root)

	_, err := run(t, cmdNew, "-c", cfg, "--date", "2026-11-02", "2026-10")
	if err == nil || !strings.Contains(err.Error(), "are both invoice DUP but differ") {
		t.Errorf("got %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, "2026-11", "invoice.json")); err == nil {
		t.Error("a draft was written")
	}
}

func TestWorkDates(t *testing.T) {
	cases := []struct {
		name            string
		today           string
		month           string
		named           bool
		date            string
		service, to, on string
		errHas          string
	}{
		{name: "last month, issued today", today: "2026-12-01", service: "2026-11-01", to: "2026-11-30", on: "2026-12-01"},
		{name: "last month, issued today though the 1st is past", today: "2026-11-20", service: "2026-10-01", to: "2026-10-31", on: "2026-11-20"},
		{name: "a month named, issued today when that is later", today: "2026-12-01", month: "2026-09", named: true, service: "2026-09-01", to: "2026-09-30", on: "2026-12-01"},
		{name: "a date given", today: "2026-12-01", date: "2026-12-05", service: "2026-11-01", to: "2026-11-30", on: "2026-12-05"},
		{name: "issued on the last day of the work", today: "2026-12-01", month: "2026-11", named: true, date: "2026-11-30", service: "2026-11-01", to: "2026-11-30", on: "2026-11-30"},
		{name: "a date before the work ends", today: "2026-12-01", date: "2026-11-29", errHas: "issue date 2026-11-29 is before the work ends on 2026-11-30"},
		{name: "a month that is no month", today: "2026-12-01", month: "x", named: true, errHas: `month "x" is not like 2026-11`},
		{name: "a date that is no date", today: "2026-12-01", date: "soon", errHas: `--date wants a date like 2026-12-01, got "soon"`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := workDates(day(t, c.today), c.month, c.named, c.date)
			if c.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), c.errHas) {
					t.Fatalf("got %v, want an error with %q", err, c.errHas)
				}

				return
			}

			want := newDates{service: day(t, c.service), serviceTo: day(t, c.to), issued: day(t, c.on)}
			if err != nil || got != want {
				t.Errorf("got %+v, %v, want %+v", got, err, want)
			}
		})
	}
}

func TestCreateNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	write := func(text string) func(*os.File) error {
		return func(f *os.File) error {
			_, err := f.WriteString(text)
			return err
		}
	}

	if err := createNew(path, 0o600, write("first")); err != nil {
		t.Fatal(err)
	}

	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", st.Mode().Perm())
	}

	// never over a file that is there
	err := createNew(path, 0o600, write("second"))
	if b, _ := os.ReadFile(path); err == nil || err.Error() != path+" already exists, leaving it alone" || string(b) != "first" {
		t.Errorf("second create: %v, content %q", err, b)
	}

	// a write that fails halfway leaves no file
	broken := filepath.Join(dir, "b.txt")
	err = createNew(broken, 0o644, func(f *os.File) error {
		if err := write("half")(f); err != nil {
			return err
		}

		return errors.New("disk full")
	})
	if err == nil || err.Error() != broken+": disk full" {
		t.Errorf("failed write: %v", err)
	}
	if _, err := os.Stat(broken); !os.IsNotExist(err) {
		t.Errorf("a half-written file is left: %v", err)
	}
}

// new writes through createNew: the folder is made, an existing file stays.
func TestWriteNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "2026-12", "invoice.json")

	if err := writeNewFile(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}

	err := writeNewFile(path, []byte("other"))
	if b, _ := os.ReadFile(path); err == nil || !strings.Contains(err.Error(), "already exists") || string(b) != "{}" {
		t.Errorf("second write: %v, content %q", err, b)
	}
}

// A write that fails part-way leaves no file: a partial invoice.json would be
// read as the draft.
func TestWriteNewFileRemovesAPartialFile(t *testing.T) {
	if path := os.Getenv(childPathEnv); path != "" {
		writeUnderLimitAndExit(path)
	}

	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{}); err != nil {
		t.Skip(err)
	}

	path := filepath.Join(t.TempDir(), "2026-12", "invoice.json")

	// the limit is per process, so the test process must not carry it: its own
	// log files would then fail to write
	cmd := exec.Command(os.Args[0], "-test.run=^TestWriteNewFileRemovesAPartialFile$")
	cmd.Env = append(os.Environ(), childPathEnv+"="+path)

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the child did not see the write fail: %v\n%s", err, out)
	}

	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the partial file is still there: %v", err)
	}
}

const childPathEnv = "RYCZALT_TEST_WRITE_PATH"

// writeUnderLimitAndExit is the child side: it lowers the limit to 10 bytes,
// writes 100 and exits with 0 when the write failed, 3 when it did not and 4
// when the limit could not be set.
func writeUnderLimitAndExit(path string) {
	// a write past the limit must fail with an error, not kill the process
	signal.Ignore(syscall.SIGXFSZ)

	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		fmt.Println(err)
		os.Exit(4)
	}

	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 10, Max: old.Max}); err != nil {
		fmt.Println(err)
		os.Exit(4)
	}

	if err := writeNewFile(path, []byte(strings.Repeat("x", 100))); err == nil {
		fmt.Println("the write succeeded")
		os.Exit(3)
	}

	os.Exit(0)
}
