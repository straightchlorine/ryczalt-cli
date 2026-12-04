package archive

import (
	"os"
	"path/filepath"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

func TestKSeFFileNames(t *testing.T) {
	if got := KSeFXMLName("FV/2026 11"); got != "ksef-FV-2026-11.xml" {
		t.Errorf("got %q", got)
	}

	if got := KSeFReceiptName("FV/2026 11"); got != "ksef-FV-2026-11.upo.xml" {
		t.Errorf("got %q", got)
	}

	if got := receiptName("2026-11/ksef-INV-11.xml"); got != "2026-11/ksef-INV-11.upo.xml" {
		t.Errorf("got %q", got)
	}
}

// The month folders come oldest first; a symlinked one is followed, and what
// is not a folder named like a month, or not a directory, is left out.
func TestMonthDirs(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-02/invoice.json": "{}",
		"2026-01/invoice.json": "{}",
		"2026-13/invoice.json": "{}",
		"notes/invoice.json":   "{}",
		"2026-04":              "a file, not a folder",
	})
	elsewhere := archivetest.WriteTree(t, map[string]string{"invoice.json": "{}"})

	if err := os.Symlink(elsewhere, filepath.Join(root, "2026-03")); err != nil {
		t.Skip(err)
	}

	if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "2026-05")); err != nil {
		t.Fatal(err)
	}

	months, err := monthDirs(root)
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, m := range months {
		names = append(names, m.name)
	}

	if got := len(months); got != 4 || names[0] != "2026-01" || names[1] != "2026-02" ||
		names[2] != "2026-03" || names[3] != "2026-05" {
		t.Fatalf("got %v", names)
	}

	if want, _ := filepath.EvalSymlinks(elsewhere); months[2].dir != want || months[2].err != nil {
		t.Errorf("the symlinked month is at %q, want %q", months[2].dir, want)
	}

	if months[3].err == nil {
		t.Error("a symlink to nowhere should carry its error")
	}
}
