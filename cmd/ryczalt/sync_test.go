package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// syncSetup is an aws that logs its calls to the file it returns, and a config
// whose archive is root and whose [r2] has a bucket.
func syncSetup(t *testing.T, root string) (cfg, log string) {
	t.Helper()
	log = filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", log)

	aws := fakeTool(t, "aws", `echo "aws $*" >> "$CALLS"`)
	t.Setenv("PATH", filepath.Dir(aws)+":"+os.Getenv("PATH"))

	return writeConfig(t, root, "[r2]\nbucket=invoices\n"), log
}

// Sync does not read the invoices. A KOR correction makes archive.Read fail, but not sync.
func TestSyncWithAnUnreadableInvoice(t *testing.T) {
	meta := filepath.Join("2026-09", ".ksef", "meta.json")
	root := archivetest.WriteTree(t, map[string]string{
		"2026-11/ksef-INV-11.xml": strings.Replace(archivetest.FA("INV-11", "2026-11-01", "2026-10-31"), "<RodzajFaktury>VAT", "<RodzajFaktury>KOR", 1),
		meta:                      `{"invoice_number":"INV-09","ksef_number":"K-09"}`,
	})
	cfg, log := syncSetup(t, root)

	if _, _, err := archive.Read(root, archivetest.NIP); err == nil {
		t.Fatal("the test needs an archive that archive.Read refuses")
	}

	if _, err := run(t, cmdSync, "-c", cfg); err != nil {
		t.Fatalf("sync: %v", err)
	}

	if b, _ := os.ReadFile(log); !strings.HasPrefix(string(b), "aws s3 sync ") {
		t.Errorf("aws calls:\n%s", b)
	}

	// a session key is still found, in a folder whose invoices cannot be read
	mustWrite(t, filepath.Join(root, meta), []byte(`{"invoice_number":"INV-09","aes_key_hex":"00"}`))
	if _, err := run(t, cmdSync, "-c", cfg); err == nil || !strings.Contains(err.Error(), meta+": KSeF session key in clear text") {
		t.Errorf("sync with a key: %v", err)
	}
}

// With no month folder in the archive, --delete would empty the bucket, and
// aws does not run, whatever the answer or --yes.
func TestSyncDeleteRefusesAnArchiveWithoutMonthFolders(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"notes/readme.txt": "not a month"})
	cfg, log := syncSetup(t, root)

	_, err := run(t, cmdSync, "-c", cfg, "--delete", "--yes")

	var exit exitError
	want := "the archive at " + root + " holds no YYYY-MM folder; refusing --delete, which would empty the bucket"
	if !errors.As(err, &exit) || exit.code != 2 || err.Error() != want {
		t.Errorf("got %v, want exit 2 and %q", err, want)
	}

	if b, _ := os.ReadFile(log); len(b) != 0 {
		t.Errorf("aws was called:\n%s", b)
	}
}

// --delete asks before it deletes: yes goes on, no or no answer does nothing,
// and without a terminal it needs --yes.
func TestSyncDeleteAsksFirst(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-11/note.txt": "x"})
	cfg, log := syncSetup(t, root)
	question := "delete from the bucket the files that are not in the archive? [y/N] "

	cases := []struct {
		name      string
		args      []string
		stdin     string
		terminal  bool
		wantAws   bool
		wantAsked bool
		wantErr   string
		wantOut   string
	}{
		{name: "--yes", args: []string{"--yes"}, wantAws: true},
		{name: "-y", args: []string{"-y"}, wantAws: true},
		{name: "answer y", stdin: "y\n", terminal: true, wantAws: true, wantAsked: true},
		{name: "answer n", stdin: "n\n", terminal: true, wantAsked: true, wantOut: "[ INFO ] nothing deleted\n"},
		{name: "no answer", terminal: true, wantAsked: true, wantOut: "[ INFO ] nothing deleted\n"},
		{
			name:    "no terminal",
			stdin:   "y\n",
			wantErr: "--delete asks before it deletes, and there is no terminal to ask on; run it from a terminal, or pass --yes",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withStdin(t, c.stdin, c.terminal)
			mustWrite(t, log, nil)

			out, err := run(t, cmdSync, append([]string{"-c", cfg, "--delete"}, c.args...)...)
			if c.wantErr != "" {
				var exit exitError
				if !errors.As(err, &exit) || exit.code != 2 || err.Error() != c.wantErr {
					t.Errorf("got %v, want exit 2 and %q", err, c.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}

			if asked := strings.Contains(out, question); asked != c.wantAsked {
				t.Errorf("asked = %v, want %v:\n%s", asked, c.wantAsked, out)
			}
			if !strings.Contains(out, c.wantOut) {
				t.Errorf("out lacks %q:\n%s", c.wantOut, out)
			}

			b, _ := os.ReadFile(log)
			if ran := strings.Contains(string(b), "--delete"); ran != c.wantAws {
				t.Errorf("aws with --delete = %v, want %v:\n%s", ran, c.wantAws, b)
			}
		})
	}
}

// A sync that deletes nothing asks nothing.
func TestSyncWithoutDeleteAsksNothing(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-11/note.txt": "x"})
	cfg, log := syncSetup(t, root)
	withStdin(t, "", false)

	out, err := run(t, cmdSync, "-c", cfg)
	if err != nil || strings.Contains(out, "[y/N]") {
		t.Fatalf("got %v\n%s", err, out)
	}

	if b, _ := os.ReadFile(log); !strings.HasPrefix(string(b), "aws s3 sync ") {
		t.Errorf("aws calls:\n%s", b)
	}
}
