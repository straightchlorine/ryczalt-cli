package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// ryczalt.conf.example is confTemplate with the archive ~/invoices and the NIP 1234563218.
func TestConfigExampleIsTemplate(t *testing.T) {
	b, err := os.ReadFile("../../ryczalt.conf.example")
	if err != nil {
		t.Fatal(err)
	}

	if want := fmt.Sprintf(confTemplate, "~/invoices", "1234563218"); string(b) != want {
		t.Errorf("ryczalt.conf.example differs from confTemplate; regenerate it")
	}
}

func TestInit(t *testing.T) {
	dir := t.TempDir()
	ksef := fakeKsef(t, "")
	t.Setenv("PATH", filepath.Dir(ksef)+":"+os.Getenv("PATH"))
	t.Setenv("CONFIG_OUT", "config=/home/jan/ksef.conf\nenv=prod\nnip=5260250274\nksef_token=set\ncache_dir=\nconvert_options=\n")
	path := filepath.Join(dir, "sub", "ryczalt.conf")

	out, err := run(t, cmdInit, "-c", path, "/srv/invoices")
	if err != nil {
		t.Fatal(err)
	}

	if want := "[ INFO ] nip taken from ksef-cli's /home/jan/ksef.conf\n"; !strings.Contains(out, want) || strings.Contains(out, "- tax.nip") {
		t.Errorf("output:\n%s\nwant the line %q and no tax.nip to fill in", out, want)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(b), "archive=/srv/invoices\n") || !strings.Contains(string(b), "nip=5260250274\n") {
		t.Errorf("config:\n%s", b)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", st.Mode().Perm())
	}

	// what is left blank is exactly what the user has to fill in
	_, err = config.Parse(strings.NewReader(string(b)))
	want := "tax.business_start: required\ntax.revenue_basis: required\nzus.chorobowa: required\nclient.calendar: required"
	if err == nil || err.Error() != want {
		t.Errorf("fresh config: got %v, want\n%s", err, want)
	}

	if err := cmdInit([]string{"-c", path}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second init: %v", err)
	}
	if err := cmdInit([]string{"-c", filepath.Join(dir, "x.conf"), "invoices"}); err == nil {
		t.Error("want an error for a relative archive")
	}

	// ksef-cli too old, with no NIP, or with one that is not valid: nip stays blank
	cases := []struct{ out, exit string }{
		{"", "2"},
		{"config=/home/jan/ksef.conf\nnip=\n", "0"},
		{"config=/home/jan/ksef.conf\nnip=5260250275\n", "0"},
	}

	for i, c := range cases {
		t.Setenv("CONFIG_OUT", c.out)
		t.Setenv("CONFIG_EXIT", c.exit)

		other := filepath.Join(dir, fmt.Sprintf("other%d.conf", i))
		out, err := run(t, cmdInit, "-c", other)
		if err != nil {
			t.Fatal(err)
		}

		if b, _ := os.ReadFile(other); !strings.Contains(string(b), "nip=\n") || !strings.Contains(out, "- tax.nip\n") {
			t.Errorf("case %d: want a blank nip, asked to fill in:\n%s", i, out)
		}
	}
}

// What init writes for the archive reads back as the same path. The reader
// has no escapes, so a path with both kinds of quote, or with a control
// character, is refused, and nothing is created.
func TestInitQuotesArchive(t *testing.T) {
	cases := []string{
		"/path with spaces/in # it",
		"/it's here",
		`/a "quoted" b`,
		"/it's a # path",
		"/plain",
	}

	for _, archive := range cases {
		path := filepath.Join(t.TempDir(), "r.conf")
		if _, err := run(t, cmdInit, "-c", path, archive); err != nil {
			t.Fatal(err)
		}

		b, _ := os.ReadFile(path)
		c, err := config.Parse(strings.NewReader(string(b)))
		if c.Archive != archive {
			t.Errorf("archive %q read back as %q (%v)", archive, c.Archive, err)
		}
	}

	refused := []struct{ archive, want string }{
		{`/it's "both"`, "has both ' and \" in it"},
		{"/a\nnip=1234563218", "has a control character in it"},
		{"/a\tb\x7f", "has a control character in it"},
	}

	for _, c := range refused {
		path := filepath.Join(t.TempDir(), "sub", "r.conf")
		_, err := run(t, cmdInit, "-c", path, c.archive)

		var exit exitError
		if !errors.As(err, &exit) || exit.code != 2 || !strings.Contains(err.Error(), c.want) {
			t.Errorf("archive %q: got %v", c.archive, err)
		}
		if _, err := os.Stat(filepath.Dir(path)); err == nil {
			t.Errorf("archive %q: a refused init left a folder behind", c.archive)
		}
	}
}

// ksef config runs before the file exists, so an init stopped there leaves
// nothing that blocks the next one.
func TestInitCreatesConfigLast(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.conf")
	t.Setenv("CONFIG_PATH", path)
	t.Setenv("SEEN", filepath.Join(t.TempDir(), "seen"))

	ksef := fakeTool(t, "ksef", `if [ -e "$CONFIG_PATH" ]; then echo exists > "$SEEN"; fi
exit 2
`)
	t.Setenv("PATH", filepath.Dir(ksef)+":"+os.Getenv("PATH"))

	if _, err := run(t, cmdInit, "-c", path, "/srv/invoices"); err != nil {
		t.Fatal(err)
	}

	if b, err := os.ReadFile(os.Getenv("SEEN")); err == nil {
		t.Errorf("the config existed when ksef config ran: %s", b)
	}
}

// An existing config is refused before ksef-cli is started.
func TestInitExistingConfigDoesNotStartKsef(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.conf")
	mustWrite(t, path, []byte("mine"))

	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("CALLS", calls)

	ksef := fakeTool(t, "ksef", `echo "$*" >> "$CALLS"`)
	t.Setenv("PATH", filepath.Dir(ksef)+":"+os.Getenv("PATH"))

	err := cmdInit([]string{"-c", path})
	if err == nil || err.Error() != path+" already exists, leaving it alone" {
		t.Errorf("got %v", err)
	}

	if b, err := os.ReadFile(calls); err == nil {
		t.Errorf("ksef was started: %s", b)
	}
	if b, _ := os.ReadFile(path); string(b) != "mine" {
		t.Errorf("the config changed: %q", b)
	}
}

// When ksef config gives a nip and no config= line, the INFO line does not
// name a file.
func TestInitNipWithoutConfigLine(t *testing.T) {
	ksef := fakeKsef(t, "")
	t.Setenv("PATH", filepath.Dir(ksef)+":"+os.Getenv("PATH"))
	t.Setenv("CONFIG_OUT", "nip=5260250274\n")

	out, err := run(t, cmdInit, "-c", filepath.Join(t.TempDir(), "r.conf"))
	if err != nil {
		t.Fatal(err)
	}

	if want := "[ INFO ] nip taken from ksef-cli\n"; !strings.Contains(out, want) {
		t.Errorf("output:\n%s\nwant the line %q", out, want)
	}
}
