package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

func TestAdd(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-10/ksef-INV-10.xml": archivetest.FA("INV-10", "2026-10-01", "2026-09-30"),
		"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31"),
	})

	cfg := writeConfig(t, root)

	downloads := t.TempDir()
	pdf := filepath.Join(downloads, "INV-11.pdf")
	mustWrite(t, pdf, []byte("%PDF-1.7 invoice"))

	if _, err := run(t, cmdAdd, "-c", cfg, pdf); err != nil {
		t.Fatal(err)
	}

	if b, err := os.ReadFile(filepath.Join(root, "2026-11", "INV-11.pdf")); err != nil || string(b) != "%PDF-1.7 invoice" {
		t.Errorf("not copied into the newest invoice's month: %v", err)
	}
	if _, err := os.Stat(pdf); err != nil {
		t.Error("a copy must leave the original")
	}

	if _, err := run(t, cmdAdd, "-c", cfg, pdf); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second add: %v", err)
	}

	// --move (-m) into a month given by hand, a folder that does not exist yet
	if _, err := run(t, cmdAdd, "-c", cfg, "-m", "-y", "--month", "2026-12", pdf); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(root, "2026-12", "INV-11.pdf")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(pdf); !os.IsNotExist(err) {
		t.Error("--move must remove the original")
	}

	if _, err := run(t, cmdAdd, "-c", cfg, "--month", "12-2026", filepath.Join(root, "2026-12", "INV-11.pdf")); err == nil {
		t.Error("want an error for a month written backwards")
	}
}

// Two sources with one name each pass the check against the destination, so the
// first would be moved and the second would fail. Add refuses before anything moves.
func TestAddRefusesSameName(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31")})
	cfg := writeConfig(t, root)

	a, b := filepath.Join(t.TempDir(), "x.pdf"), filepath.Join(t.TempDir(), "x.pdf")
	mustWrite(t, a, []byte("a"))
	mustWrite(t, b, []byte("b"))

	_, err := run(t, cmdAdd, "-c", cfg, "--move", a, b)
	if err == nil || !strings.Contains(err.Error(), "have the same name") {
		t.Errorf("got %v", err)
	}

	cases := []string{a, b}

	for _, src := range cases {
		if _, err := os.Stat(src); err != nil {
			t.Errorf("%s was touched: %v", src, err)
		}
	}

	if _, err := os.Stat(filepath.Join(root, "2026-11", "x.pdf")); err == nil {
		t.Error("something was copied")
	}
}

// "--" ends the flags, so a file whose name starts with a dash can be added.
func TestAddFileWithLeadingDash(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31")})
	cfg := writeConfig(t, root)

	dir := t.TempDir()
	t.Chdir(dir)

	// no config is found by default, whatever the user has
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("RYCZALT_CONFIG", "")
	mustWrite(t, filepath.Join(dir, "-b.pdf"), []byte("b"))
	mustWrite(t, filepath.Join(dir, "-c"), []byte("c")) // named like the config flag

	if _, err := run(t, cmdAdd, "--", "-b.pdf"); err == nil || !strings.Contains(err.Error(), "start from ryczalt.conf.example") {
		t.Errorf("without a config the file must still be read as a file: %v", err)
	}

	// the second file is named like a flag add has; after -- it is a file
	if _, err := run(t, cmdAdd, "-c", cfg, "--", "-b.pdf", "-c"); err != nil {
		t.Fatal(err)
	}

	if b, err := os.ReadFile(filepath.Join(root, "2026-11", "-c")); err != nil || string(b) != "c" {
		t.Errorf("-c not copied as a file: %v", err)
	}

	if b, err := os.ReadFile(filepath.Join(root, "2026-11", "-b.pdf")); err != nil || string(b) != "b" {
		t.Errorf("not copied: %v", err)
	}
}

// --move deletes the originals, so it asks before it copies anything. Only a
// yes moves; --yes answers for the user.
func TestAddMoveAsks(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		stdin     string
		terminal  bool
		wantMoved bool
		wantInfo  bool
	}{
		{name: "--yes", args: []string{"--yes"}, wantMoved: true},
		{name: "-y without a terminal", args: []string{"-y"}, wantMoved: true},
		{name: "answer y", stdin: "y\n", terminal: true, wantMoved: true},
		{name: "answer n", stdin: "n\n", terminal: true, wantInfo: true},
		{name: "no answer", terminal: true, wantInfo: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := archivetest.WriteTree(t, map[string]string{"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31")})
			cfg := writeConfig(t, root)
			withStdin(t, c.stdin, c.terminal)

			src := filepath.Join(t.TempDir(), "INV-11.pdf")
			mustWrite(t, src, []byte("pdf"))

			out, err := run(t, cmdAdd, append([]string{"-c", cfg, "--move"}, append(c.args, src)...)...)
			if err != nil {
				t.Fatal(err)
			}

			_, srcErr := os.Stat(src)
			_, dstErr := os.Stat(filepath.Join(root, "2026-11", "INV-11.pdf"))

			if moved := srcErr != nil && dstErr == nil; moved != c.wantMoved {
				t.Errorf("moved is %v, want %v (source: %v, copy: %v)", moved, c.wantMoved, srcErr, dstErr)
			}
			if !c.wantMoved && (srcErr != nil || dstErr == nil) {
				t.Errorf("a refused move touched the files (source: %v, copy: %v)", srcErr, dstErr)
			}

			info := "nothing moved; without --move the files are copied"
			if strings.Contains(out, info) != c.wantInfo {
				t.Errorf("output:\n%s\nwant the INFO line %q: %v", out, info, c.wantInfo)
			}
		})
	}
}

// Without a terminal and without --yes there is nobody to ask: add refuses
// with a usage error and copies nothing.
func TestAddMoveWithoutTerminalRefuses(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31")})
	cfg := writeConfig(t, root)
	withStdin(t, "y\n", false)

	src := filepath.Join(t.TempDir(), "INV-11.pdf")
	mustWrite(t, src, []byte("pdf"))

	var exit exitError
	_, err := run(t, cmdAdd, "-c", cfg, "--move", src)
	if !errors.As(err, &exit) || exit.code != 2 || !strings.Contains(err.Error(), "run it from a terminal, or pass --yes") {
		t.Errorf("got %v", err)
	}

	if _, err := os.Stat(src); err != nil {
		t.Errorf("the source was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "2026-11", "INV-11.pdf")); err == nil {
		t.Error("something was copied")
	}
}

// A plain add copies and asks nothing, even without a terminal.
func TestAddCopyDoesNotAsk(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31")})
	cfg := writeConfig(t, root)
	withStdin(t, "", false)

	src := filepath.Join(t.TempDir(), "INV-11.pdf")
	mustWrite(t, src, []byte("pdf"))

	if _, err := run(t, cmdAdd, "-c", cfg, src); err != nil {
		t.Fatal(err)
	}
}

// When a later file fails, the earlier ones are already in place; add reports
// them before it returns the error.
func TestAddReportsTheFilesDoneBeforeAnError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads an unreadable file")
	}

	root := archivetest.WriteTree(t, map[string]string{"2026-11/ksef-INV-11.xml": archivetest.FA("INV-11", "2026-11-01", "2026-10-31")})
	cfg := writeConfig(t, root)

	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "b.pdf")
	mustWrite(t, first, []byte("a"))
	mustWrite(t, second, []byte("b"))

	if err := os.Chmod(second, 0); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, cmdAdd, "-c", cfg, first, second)
	if err == nil || !strings.Contains(err.Error(), "b.pdf") {
		t.Fatalf("want an error naming the second file, got %v", err)
	}

	if want := "[  OK  ] copied " + filepath.Join(root, "2026-11", "a.pdf") + "\n"; !strings.Contains(out, want) {
		t.Errorf("output:\n%s\nwant the line %q", out, want)
	}
}
