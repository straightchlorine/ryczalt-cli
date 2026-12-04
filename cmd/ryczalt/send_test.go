package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
)

// r2KsefConf is the ksef-cli config of the tests that send and upload; ryczalt
// only passes it on, it does not read it.
const r2KsefConf = "/etc/ksef.conf"

// r2Archive is an archive with one EUR draft, INV-11 for the work of October,
// and a ksef and an aws that log their calls to $CALLS and report as the real
// ones do. It returns the config, the archive and the log.
func r2Archive(t *testing.T) (cfg, root, log string) {
	t.Helper()
	var nbpCalls []string
	fakeNBP(t, &nbpCalls) // its last table is 212/A of 2026-10-30, 4.3955
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	log = filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	// ksef: record the call, write the FA(3) and a UPO the way ksef-cli does
	ksef := fakeKsef(t, `echo "ksef $* KSEF_CONFIG=$KSEF_CONFIG" >> "$CALLS"
for a; do out=$a; done
cat "$FA" > "$out"
echo '<Potwierdzenie><Dokument><NumerKSeFDokumentu>K-11</NumerKSeFDokumentu><NumerFaktury>INV-11</NumerFaktury><TrybWysylki>Online</TrybWysylki></Dokument></Potwierdzenie>' > "${out%.xml}.upo.xml"
`)
	// aws: record the call and report the way aws s3 sync does
	aws := fakeTool(t, "aws", `echo "aws $*" >> "$CALLS"
case "$*" in
*--dryrun) pre="(dryrun) " ;;
esac
echo "${pre}upload: ../../srv/2026-11/invoice.json to s3://invoices/2026-11/invoice.json"
echo "${pre}upload: ../../srv/2026-11/ksef-INV-11.xml to s3://invoices/2026-11/ksef-INV-11.xml"
echo "${pre}delete: s3://invoices/2026-10/old.pdf"
echo "something else"
exit "${AWS_EXIT:-0}"
`)
	t.Setenv("PATH", filepath.Dir(aws)+":"+os.Getenv("PATH"))

	faFile := filepath.Join(t.TempDir(), "fa.xml")
	mustWrite(t, faFile, []byte(archivetest.FA("INV-11", "2026-11-01", "2026-10-31")))
	t.Setenv("FA", faFile)

	root = archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": novemberDraft(),
	})

	t.Setenv("CONFIG_OUT", "config="+r2KsefConf+"\nenv=prod\nnip=\nksef_token=set\ncache_dir=/tmp\nconvert_options=\n")
	cfg = writeConfig(t, root, "[ksef]\nbin="+ksef+"\nconfig="+r2KsefConf+"\n[r2]\nbucket=invoices\nprofile=r2\n")

	return cfg, root, log
}

// novemberDraft is the Invoify template as INV-11, for the work of October and
// issued on 1 November, with each old/new pair of replace applied after that.
func novemberDraft(replace ...string) string {
	base := []string{"DEV-2026-10-001", "INV-11", septemberWork, octoberWork, "2026-10-01T", "2026-11-01T"}

	return draftTree(append(base, replace...)...)
}

// plnDraft is novemberDraft in PLN, which needs no exchange rate.
func plnDraft() string { return novemberDraft(`"currency":"EUR"`, `"currency":"PLN"`) }

// A send runs ksef with the rate of the revenue register, saves the FA(3) and
// its UPO, and copies the archive to R2, reporting the files by key.
func TestSendConvertsAndUploads(t *testing.T) {
	cfg, root, log := r2Archive(t)

	out, err := run(t, cmdSend, "-c", cfg)
	if err != nil {
		t.Fatal(err)
	}

	if want := "[ INFO ] rate 4.3955 PLN per EUR, NBP table 212/A/NBP/2026 of 2026-10-30, as in the revenue register\n"; !strings.Contains(out, want) {
		t.Errorf("report:\n%s\nwant the line %q", out, want)
	}

	// the copy to R2 is reported by key, under one line with the count
	wantR2 := "something else\n" +
		"[  OK  ] R2 bucket invoices: 2 uploaded\n" +
		"  upload  2026-11/invoice.json\n" +
		"  upload  2026-11/ksef-INV-11.xml\n" +
		"  delete  2026-10/old.pdf\n"
	if !strings.HasSuffix(out, wantR2) {
		t.Errorf("report:\n%s\nwant it to end with\n%s", out, wantR2)
	}

	b, _ := os.ReadFile(log)
	calls := strings.Split(strings.TrimSpace(string(b)), "\n")

	dir := filepath.Join(root, "2026-11")
	wantKsef := "ksef convert --send --sale-date 2026-10-31 --rate 4.3955 " + filepath.Join(dir, "invoice.json") + " " +
		filepath.Join(dir, "ksef-INV-11.xml") + " KSEF_CONFIG=" + r2KsefConf
	if len(calls) != 2 || calls[0] != wantKsef || !strings.HasPrefix(calls[1], "aws s3 sync "+root+" s3://invoices/ --profile r2 --exclude .stfolder") {
		t.Errorf("calls:\n%s\nwant first\n%s", b, wantKsef)
	}

	if _, err := os.Stat(filepath.Join(dir, "ksef-INV-11.upo.xml")); err != nil {
		t.Error(err)
	}
}

// Once an invoice is sent there is nothing more to send, and the archive reads
// its UPO.
func TestSendAgainAfterSent(t *testing.T) {
	cfg, root, _ := r2Archive(t)

	if _, err := run(t, cmdSend, "-c", cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, cmdSend, "-c", cfg); err == nil || !strings.Contains(err.Error(), "no invoice waiting") {
		t.Errorf("second send: %v", err)
	}

	invs, _, err := archive.Read(root, archivetest.NIP)
	if err != nil || len(invs) != 1 || invs[0].KSeFNumber != "K-11" {
		t.Errorf("after send: %+v %v", invs, err)
	}
}

// A dry run of sync --delete reports what would happen, and asks nothing.
func TestSyncDryRunWithDelete(t *testing.T) {
	cfg, _, log := r2Archive(t)
	withStdin(t, "", false)

	out, err := run(t, cmdSync, "-c", cfg, "--delete", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}

	if want := "[ INFO ] dry run, R2 bucket invoices: 2 to upload, 1 to delete\n  upload  2026-11/invoice.json\n"; !strings.Contains(out, want) {
		t.Errorf("dry run:\n%s\nwant\n%s", out, want)
	}

	b, _ := os.ReadFile(log)
	if last := strings.Split(strings.TrimSpace(string(b)), "\n"); !strings.HasSuffix(last[len(last)-1], "--delete --dryrun") {
		t.Errorf("sync flags: %s", last[len(last)-1])
	}
}

// aws failing is not reported as done.
func TestSyncWhenAwsFails(t *testing.T) {
	cfg, _, _ := r2Archive(t)
	t.Setenv("AWS_EXIT", "1")

	out, err := run(t, cmdSync, "-c", cfg)
	if err == nil || !strings.Contains(out, "[ FAIL ] R2 bucket invoices: 2 uploaded\n") {
		t.Errorf("failed sync: %v\n%s", err, out)
	}
}

// A PLN invoice gets no --rate, since it has no exchange rate.
func TestSendPLN(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	ksef := fakeKsef(t, `echo "ksef $*" >> "$CALLS"`)
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": plnDraft(),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n")

	if _, err := run(t, cmdSend, "-c", cfg); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(log)
	if got := string(b); strings.Contains(got, "--rate") || !strings.HasPrefix(got, "ksef convert --send --sale-date 2026-10-31 ") {
		t.Errorf("calls: %s", got)
	}
}

// A draft with its dates in the display form is offered like any other.
func TestSendDisplayDates(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	ksef := fakeKsef(t, `echo "ksef $*" >> "$CALLS"`)
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": draftTree(
			"DEV-2026-10-001", "INV-11", septemberWork, octoberWork, `"currency":"EUR"`, `"currency":"PLN"`,
			"2026-10-01T00:00:00.000Z", "November 1, 2026", "2026-10-08T00:00:00.000Z", "November 8, 2026",
		),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n")

	if _, err := run(t, cmdSend, "-c", cfg); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(log)
	if got := string(b); !strings.HasPrefix(got, "ksef convert --send --sale-date 2026-10-31 ") {
		t.Errorf("calls: %s", got)
	}
}

// Declining at ksef-cli's prompt leaves no UPO and no XML. A second send offers
// the invoice from its draft, which the archive reads as the invoice.
func TestSendAgainAfterDeclined(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	faFile := filepath.Join(t.TempDir(), "fa.xml")
	mustWrite(t, faFile, []byte(archivetest.FA("INV-11", "2026-11-01", "2026-10-31")))
	t.Setenv("FA", faFile)

	ksef := fakeKsef(t, `echo "$*" >> "$CALLS"
for a; do out=$a; done
cat "$FA" > "$out"
`)
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": plnDraft(),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n")

	if _, err := run(t, cmdSend, "-c", cfg, "--yes"); err != nil {
		t.Fatal(err)
	}

	// the draft is changed to the next month's work, issued a month later
	draft := filepath.Join(root, "2026-11", "invoice.json")
	b, _ := os.ReadFile(draft)
	mustWrite(t, draft, []byte(strings.NewReplacer("2026-11-01T", "2026-12-01T",
		octoberWork, "from 01 November 2026 to 30 November 2026").Replace(string(b))))

	if _, err := run(t, cmdSend, "-c", cfg, "--yes"); err != nil {
		t.Fatal(err)
	}

	b, _ = os.ReadFile(log)
	calls := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(calls) != 2 || !strings.Contains(calls[1], " "+draft+" ") {
		t.Fatalf("calls:\n%s", b)
	}

	// each call carries the sale date of the draft it was given
	if !strings.Contains(calls[0], "--sale-date 2026-10-31") || !strings.Contains(calls[1], "--sale-date 2026-11-30") {
		t.Errorf("sale dates:\n%s", b)
	}
}

// send warns about what ksef config reports and says nothing about the
// invoice date (ksef-cli does).
func TestSendKsefSettingsWarnings(t *testing.T) {
	var nbpCalls []string
	fakeNBP(t, &nbpCalls)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	ksef := fakeKsef(t, "")
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": novemberDraft(),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n")

	t.Setenv("CONFIG_OUT", "config=\nenv=test\nnip=\nksef_token=unset\ncache_dir=\nconvert_options=--paid --note a=b\n")
	out, err := run(t, cmdSend, "-c", cfg)
	if err != nil {
		t.Fatal(err)
	}

	wants := []string{
		"[ WARN ] ksef-cli is set to env=test: this goes to the KSeF test environment, not to the real one\n",
		"[ WARN ] ksef-cli has convert_options=--paid --note a=b: they apply to this invoice too\n",
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}

	if strings.Contains(out, "Offline") || strings.Contains(out, "new --date") {
		t.Errorf("send warns about the invoice date:\n%s", out)
	}

	cases := []struct{ name, out, exit string }{
		{"prod and no options", "env=prod\nconvert_options=\n", "0"},
	}
	for _, c := range cases {
		t.Setenv("CONFIG_OUT", c.out)
		t.Setenv("CONFIG_EXIT", c.exit)

		if out, err := run(t, cmdSend, "-c", cfg); err != nil || strings.Contains(out, "WARN") {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
	}
}

// A ksef that fails says what happened itself; send points at it, and does
// not push to R2.
func TestSendKsefFails(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	ksef := fakeKsef(t, "exit 1")
	aws := fakeTool(t, "aws", `echo "aws $*" >> "$CALLS"`)
	t.Setenv("PATH", filepath.Dir(aws)+":"+os.Getenv("PATH"))

	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": plnDraft(),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n[r2]\nbucket=invoices\n")

	_, err := run(t, cmdSend, "-c", cfg)
	if err == nil || err.Error() != "ksef: exit status 1; ksef-cli's lines above say what happened" {
		t.Errorf("got %v", err)
	}

	if b, _ := os.ReadFile(log); len(b) != 0 {
		t.Errorf("calls after a failed send:\n%s", b)
	}
}

func TestSendRefusals(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-10/invoice.json": archivetest.InvoifyTemplate,
		"2026-11/invoice.json": novemberDraft(),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin=/nonexistent/ksef\n")

	if _, err := run(t, cmdSend, "-c", cfg); err == nil || !strings.Contains(err.Error(), "several invoices wait") {
		t.Errorf("two drafts: %v", err)
	}
	if _, err := run(t, cmdSend, "-c", cfg, "2026-10"); err == nil || !strings.Contains(err.Error(), "install ksef-cli") {
		t.Errorf("missing ksef: %v", err)
	}
	if _, err := run(t, cmdSend, "-c", cfg, "2026-08"); err == nil || err.Error() != "no invoice for work in 2026-08 is waiting to be sent" {
		t.Errorf("month without a draft: %v", err)
	}
	if _, err := run(t, cmdSync, "-c", cfg); err == nil || !strings.Contains(err.Error(), "no [r2] bucket") {
		t.Errorf("sync without r2: %v", err)
	}
}

// The upload copies the whole archive, so a session key in clear text in any
// .ksef/meta.json stops it: sync refuses, and the upload after a send is
// skipped with a warning while the send itself stands.
func TestUploadRefusesSessionKey(t *testing.T) {
	var nbpCalls []string
	fakeNBP(t, &nbpCalls)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	ksef := fakeKsef(t, `for a; do out=$a; done
cat "$FA" > "$out"
echo '<Potwierdzenie><Dokument><NumerKSeFDokumentu>K-11</NumerKSeFDokumentu><NumerFaktury>INV-11</NumerFaktury><TrybWysylki>Online</TrybWysylki></Dokument></Potwierdzenie>' > "${out%.xml}.upo.xml"
`)
	aws := fakeTool(t, "aws", `echo "aws $*" >> "$CALLS"`)
	t.Setenv("PATH", filepath.Dir(aws)+":"+os.Getenv("PATH"))

	faFile := filepath.Join(t.TempDir(), "fa.xml")
	mustWrite(t, faFile, []byte(archivetest.FA("INV-11", "2026-11-01", "2026-10-31")))
	t.Setenv("FA", faFile)

	meta := filepath.Join("2026-09", ".ksef", "meta.json")
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": novemberDraft(),
		meta:                   `{"invoice_number":"INV-09","ksef_number":"K-09","aes_key_hex":"00","aes_iv_hex":"00"}`,
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n[r2]\nbucket=invoices\n")

	out, err := run(t, cmdSend, "-c", cfg)
	if err != nil {
		t.Fatal(err)
	}

	want := "[ WARN ] not uploading to R2: " + meta + ": KSeF session key in clear text; delete aes_key_hex and aes_iv_hex\n"
	if !strings.Contains(out, want) {
		t.Errorf("send:\n%s\nwant the line %q", out, want)
	}

	if _, err := os.Stat(filepath.Join(root, "2026-11", "ksef-INV-11.upo.xml")); err != nil {
		t.Error("the send must stand:", err)
	}

	_, err = run(t, cmdSync, "-c", cfg)
	if err == nil || !strings.Contains(err.Error(), meta+": KSeF session key in clear text; delete aes_key_hex and aes_iv_hex") {
		t.Errorf("sync: %v", err)
	}

	if b, _ := os.ReadFile(log); len(b) > 0 {
		t.Errorf("aws was called:\n%s", b)
	}

	// once the key is gone, sync uploads
	mustWrite(t, filepath.Join(root, meta), []byte(`{"invoice_number":"INV-09","ksef_number":"K-09"}`))
	if _, err := run(t, cmdSync, "-c", cfg); err != nil {
		t.Fatal(err)
	}

	if b, _ := os.ReadFile(log); !strings.HasPrefix(string(b), "aws s3 sync ") {
		t.Errorf("aws calls:\n%s", b)
	}
}

// A send that was declined leaves no XML: beside a draft that is renumbered
// or moved afterwards it would be counted as a second issued invoice.
func TestSendDeclinedLeavesNoXML(t *testing.T) {
	cfg, dir := sendSetup(t)
	xmlPath := filepath.Join(dir, "ksef-INV-11.xml")

	out, err := run(t, cmdSend, "-c", cfg, "--yes")
	if err != nil || strings.Contains(out, "left from an earlier send") {
		t.Fatalf("send: %v\n%s", err, out)
	}

	if _, err := os.Stat(xmlPath); !os.IsNotExist(err) {
		t.Errorf("the XML of a declined send is left: %v", err)
	}

	want := "not sent: removed the prepared ksef-INV-11.xml; ryczalt send writes it again"
	if !strings.Contains(out, want) {
		t.Errorf("no line %q in:\n%s", want, out)
	}

	// the draft moves to another folder: one invoice, not two
	root := filepath.Dir(dir)
	if err := os.Rename(dir, filepath.Join(root, "2026-12")); err != nil {
		t.Fatal(err)
	}

	invs, found, err := archive.Read(root, archivetest.NIP)
	if err != nil || len(invs) != 1 || len(found) != 0 {
		t.Errorf("got %d invoices, %v, %v", len(invs), found, err)
	}
}

// An XML that was there before the run is never removed, whatever ksef does,
// and the user is told where it comes from. One that this run wrote stays when
// ksef did not finish.
func TestSendKeepsTheXMLOfAnUnfinishedSend(t *testing.T) {
	cfg, dir := sendSetup(t)
	xmlPath := filepath.Join(dir, "ksef-INV-11.xml")

	// ksef stops after it wrote the XML: nothing says it was declined
	t.Setenv("KSEF_EXIT", "1")
	out, err := run(t, cmdSend, "-c", cfg)
	if err == nil || strings.Contains(out, "left from an earlier send") {
		t.Fatalf("first send: %v\n%s", err, out)
	}

	if _, err := os.Stat(xmlPath); err != nil {
		t.Fatalf("the XML of a send that did not finish must stay: %v", err)
	}

	// the next send says so, and ksef ending 0 without a receipt keeps the old file
	t.Setenv("KSEF_EXIT", "0")
	out, err = run(t, cmdSend, "-c", cfg)
	want := "[ INFO ] ksef-INV-11.xml is left from an earlier send that did not finish; ksef-cli sends the same file " +
		"again when the invoice has not changed, and KSeF then answers with its receipt if it already holds the invoice\n"
	if err != nil || !strings.Contains(out, want) {
		t.Errorf("second send: %v\n%s\nwant the line %q", err, out, want)
	}
	if strings.Contains(out, "not sent: removed the prepared ") {
		t.Errorf("a kept XML is reported as removed:\n%s", out)
	}

	if _, err := os.Stat(xmlPath); err != nil {
		t.Errorf("an XML from before the run was removed: %v", err)
	}
}

func TestPickDraft(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-05/invoice.json":    archivetest.Invoify("S1", "2026-05-02"),
		"2026-05/.ksef/meta.json": `{"invoice_number":"S1","ksef_number":"1234567890-20260502-ABC-01"}`,
		"2026-11/invoice.json":    archivetest.Invoify("2026-11/1", "2026-11-01"),
		"2026-12/invoice.json":    archivetest.Invoify("2026-12/1", "2026-12-01"),
		"2026-06/ksef-X.xml":      archivetest.FA("X", "2026-06-01", "2026-05-31"),
		"2026-03/invoice.json":    archivetest.Invoify("old", "2026-03-01"),
	})

	read, _, err := archive.Read(root, archivetest.NIP)
	if err != nil {
		t.Fatal(err)
	}

	byNumber := map[string]archive.Invoice{}
	for _, inv := range read {
		byNumber[inv.Number] = inv
	}

	sent, oct, nov := byNumber["S1"], byNumber["2026-11/1"], byNumber["2026-12/1"]
	xml, old := byNumber["X"], byNumber["old"]

	cases := []struct {
		name   string
		invs   []archive.Invoice
		month  string
		named  bool
		want   string
		errHas string
		code   int
	}{
		{name: "the only draft", invs: []archive.Invoice{sent, oct}, want: "2026-11/1"},
		{name: "the draft of the month named", invs: []archive.Invoice{oct, nov}, month: "2026-11", named: true, want: "2026-12/1"},
		{name: "not the XML of an invoice already sent", invs: []archive.Invoice{sent, xml}, errHas: "no invoice waiting to be sent (every invoice.json has a KSeF number)"},
		{name: "not a draft from before KSeF", invs: []archive.Invoice{old}, errHas: "no invoice waiting to be sent"},
		{name: "none for the month named", invs: []archive.Invoice{oct}, month: "2026-09", named: true, errHas: "no invoice for work in 2026-09 is waiting to be sent"},
		{name: "none at all", errHas: "no invoice waiting to be sent"},
		{name: "several without a month", invs: []archive.Invoice{oct, nov}, errHas: "several invoices wait to be sent: 2026-11/1 (2026-10), 2026-12/1 (2026-11); name the month of work", code: 2},
		{name: "a month that is no month", invs: []archive.Invoice{oct}, month: "autumn", named: true, errHas: `month "autumn" is not like 2026-11`, code: 2},
		{name: "an empty month is named, and is no month", invs: []archive.Invoice{oct}, named: true, errHas: `month "" is not like 2026-11`, code: 2},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := pickDraft(c.invs, c.month, c.named)
			if c.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), c.errHas) {
					t.Fatalf("got %v, want an error with %q", err, c.errHas)
				}

				var exit exitError
				code := 0
				if errors.As(err, &exit) {
					code = exit.code
				}
				if code != c.code {
					t.Errorf("exit code %d, want %d", code, c.code)
				}

				return
			}

			if err != nil || got.Number != c.want {
				t.Errorf("got %q, %v, want %q", got.Number, err, c.want)
			}
		})
	}
}

func TestSendRate(t *testing.T) {
	want := nbp.Rate{Mid: "4.2322", Table: "212/A/NBP/2026", Date: "2026-11-02"}
	pln := func(inv archive.Invoice) (int64, nbp.Rate, error) { return 100, want, nil }
	failing := func(inv archive.Invoice) (int64, nbp.Rate, error) { return 0, nbp.Rate{}, errors.New("no rate") }

	if got, err := sendRate(archive.Invoice{Currency: "EUR"}, pln); err != nil || got != want {
		t.Errorf("a foreign invoice: %+v, %v", got, err)
	}
	if got, err := sendRate(archive.Invoice{Currency: "PLN"}, failing); err != nil || got != (nbp.Rate{}) {
		t.Errorf("a PLN invoice asks nobody: %+v, %v", got, err)
	}
	if _, err := sendRate(archive.Invoice{Currency: "EUR"}, failing); err == nil || err.Error() != "no rate" {
		t.Errorf("a rate that cannot be had: %v", err)
	}
}

// Send does not start a ksef-cli whose config command is missing or fails.
// Without that command ksef-cli can exit 0 without a receipt for an accepted
// invoice, so a decline cannot be told from it. Nothing is written and the XML stays.
func TestSendRefusesKsefWithoutConfig(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	cases := map[string]string{"no config command": "2", "config fails": "1"}
	for name, exit := range cases {
		ksef := fakeKsef(t, `echo "ksef $*" >> "$CALLS"`)
		t.Setenv("CONFIG_OUT", "")
		t.Setenv("CONFIG_EXIT", exit)

		root := archivetest.WriteTree(t, map[string]string{
			"2026-11/invoice.json": plnDraft(),
		})
		left := filepath.Join(root, "2026-11", "ksef-INV-11.xml")
		mustWrite(t, left, []byte("left from an earlier send"))

		cfg := filepath.Join(t.TempDir(), "ryczalt.conf")
		mustWrite(t, cfg, []byte(strings.Replace(validConfig, "/srv/invoices", root, 1)+"[ksef]\nbin="+ksef+"\n"))

		_, err := run(t, cmdSend, "-c", cfg)
		if err == nil || !strings.Contains(err.Error(), "ksef config failed (exit status "+exit+")") ||
			!strings.HasSuffix(err.Error(), "; ryczalt send needs a ksef-cli newer than 0.8.0") {
			t.Errorf("%s: got %v", name, err)
		}

		if b, _ := os.ReadFile(log); len(b) != 0 {
			t.Errorf("%s: ksef ran:\n%s", name, b)
		}

		entries, _ := os.ReadDir(filepath.Join(root, "2026-11"))
		if b, _ := os.ReadFile(left); len(entries) != 2 || string(b) != "left from an earlier send" {
			t.Errorf("%s: the folder changed: %v, %q", name, entries, b)
		}
	}
}

// When only the copy to R2 fails, the error says first that the invoice was sent.
func TestSendR2CopyFails(t *testing.T) {
	t.Setenv("CONFIG_OUT", "env=prod\nconvert_options=\n")

	ksef := fakeKsef(t, `for a; do out=$a; done
echo '<Faktura/>' > "$out"
echo '<Potwierdzenie/>' > "${out%.xml}.upo.xml"
`)
	aws := fakeTool(t, "aws", "exit 1\n")
	t.Setenv("PATH", filepath.Dir(aws)+":"+os.Getenv("PATH"))

	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": plnDraft(),
	})
	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n[r2]\nbucket=invoices\n")

	_, err := run(t, cmdSend, "-c", cfg)

	want := "the invoice was sent and its receipt saved; only the copy to R2 failed, and ryczalt sync repeats it: aws s3 sync: exit status 1"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}

// When ksef-cli is not installed, the error does not ask for a newer one.
func TestSendKsefNotFound(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/invoice.json": plnDraft(),
	})
	cfg := writeConfig(t, root, "[ksef]\nbin=/nonexistent/ksef\n")

	_, err := run(t, cmdSend, "-c", cfg)
	if err == nil || err.Error() != "/nonexistent/ksef not found: install ksef-cli, or set bin= in [ksef]" {
		t.Errorf("got %v", err)
	}
}

// A receipt beside the draft that the archive does not tie to the draft's
// invoice still stops a send: ksef-cli would overwrite it.
func TestSendRefusesWhenTheReceiptExists(t *testing.T) {
	cfg, dir := sendSetup(t)
	upo := filepath.Join(dir, "ksef-INV-11.upo.xml")
	mustWrite(t, upo, []byte(archivetest.UPO([2]string{"INV-OTHER", "K-99"})))

	_, err := run(t, cmdSend, "-c", cfg)
	if want := upo + " exists: INV-11 looks sent already"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}

	if _, err := os.Stat(filepath.Join(dir, "ksef-INV-11.xml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ksef ran, or left an XML: %v", err)
	}
}

// ksef config that prints no env= is not a ksef-cli to send with: the send is
// refused before ksef runs.
func TestSendRefusesKsefConfigWithoutEnv(t *testing.T) {
	cfg, dir := sendSetup(t)

	cases := map[string]string{"nothing printed": "", "env= empty": "config=/x\nenv=\n"}
	for name, printed := range cases {
		t.Setenv("CONFIG_OUT", printed)

		_, err := run(t, cmdSend, "-c", cfg)
		if err == nil || err.Error() != "ksef config printed no env=; refusing to send" {
			t.Errorf("%s: got %v", name, err)
		}

		if _, err := os.Stat(filepath.Join(dir, "ksef-INV-11.xml")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: ksef ran: %v", name, err)
		}
	}
}

// A ksef that cannot be started for another reason than a missing file is not
// called too old.
func TestSendKsefConfigCannotStart(t *testing.T) {
	ksef := fakeKsef(t, "")
	if err := os.Chmod(ksef, 0o644); err != nil {
		t.Fatal(err)
	}

	root := archivetest.WriteTree(t, map[string]string{"2026-11/invoice.json": plnDraft()})
	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\n")

	_, err := run(t, cmdSend, "-c", cfg)
	if err == nil || !strings.Contains(err.Error(), "ksef config failed") || strings.Contains(err.Error(), "0.8.0") {
		t.Errorf("got %v", err)
	}
}

// A receipt that cannot be looked for is an error, not a decline: the prepared
// XML stays, and nothing is asked.
func TestSettleSendKeepsTheXMLWhenTheReceiptCannotBeLookedFor(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "ksef-INV-11.xml")
	upo := filepath.Join(dir, "ksef-INV-11.upo.xml")
	mustWrite(t, out, []byte("<Faktura/>"))
	if err := os.Symlink(upo, upo); err != nil {
		t.Fatal(err)
	}

	sent, err := settleSend(newReport(os.Stderr), out, upo, false, true)
	if sent || err == nil {
		t.Errorf("got sent=%v, %v, want an error", sent, err)
	}

	if _, err := os.Stat(out); err != nil {
		t.Errorf("the XML was removed: %v", err)
	}
}

// An XML that cannot be looked for before the send is an error, and ksef does
// not run.
func TestSendStopsWhenTheXMLCannotBeLookedFor(t *testing.T) {
	cfg, dir := sendSetup(t)
	out := filepath.Join(dir, "ksef-INV-11.xml")
	if err := os.Symlink(out, out); err != nil {
		t.Fatal(err)
	}

	if _, err := run(t, cmdSend, "-c", cfg, "--yes"); err == nil || !strings.Contains(err.Error(), "too many levels of symbolic links") {
		t.Errorf("got %v", err)
	}
}

// When ksef ends without a receipt, the user is asked before the prepared XML
// goes; no answer, no or no terminal keeps it, and the report says so.
func TestSendDeclinedAsksBeforeRemoving(t *testing.T) {
	question := "remove the prepared ksef-INV-11.xml? [y/N] "
	kept := "[ INFO ] kept the prepared ksef-INV-11.xml; ryczalt check warns about it until it is removed\n"

	cases := []struct {
		name     string
		stdin    string
		terminal bool
		wantGone bool
	}{
		{name: "answer y", stdin: "y\n", terminal: true, wantGone: true},
		{name: "answer n", stdin: "n\n", terminal: true},
		{name: "no answer", terminal: true},
		{name: "no terminal", stdin: "y\n"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, dir := sendSetup(t)
			withStdin(t, c.stdin, c.terminal)

			out, err := run(t, cmdSend, "-c", cfg)
			if err != nil {
				t.Fatal(err)
			}

			_, statErr := os.Stat(filepath.Join(dir, "ksef-INV-11.xml"))
			if gone := errors.Is(statErr, fs.ErrNotExist); gone != c.wantGone {
				t.Errorf("XML gone = %v, want %v (%v)", gone, c.wantGone, statErr)
			}

			if asked := strings.Contains(out, question); asked != c.terminal {
				t.Errorf("asked = %v, want %v:\n%s", asked, c.terminal, out)
			}
			if keptSaid := strings.Contains(out, kept); keptSaid == c.wantGone {
				t.Errorf("kept line = %v, want %v:\n%s", keptSaid, !c.wantGone, out)
			}
		})
	}
}

// The upload after a send is skipped with a warning when the archive cannot be
// checked for session keys, and the send stands.
func TestUploadAfterSendWhenTheKeyCheckFails(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	aws := fakeTool(t, "aws", `echo "aws $*" >> "$CALLS"`)
	t.Setenv("PATH", filepath.Dir(aws)+":"+os.Getenv("PATH"))

	c := config.Config{Archive: filepath.Join(t.TempDir(), "gone"), R2: config.R2{Bucket: "invoices"}}

	out, err := run(t, func([]string) error { return uploadAfterSend(c, newReport(os.Stderr)) })
	if err != nil || !strings.Contains(out, "[ WARN ] not uploading to R2: the archive could not be checked for session keys: ") {
		t.Errorf("got %v\n%s", err, out)
	}

	if b, _ := os.ReadFile(log); len(b) != 0 {
		t.Errorf("aws was called:\n%s", b)
	}
}
