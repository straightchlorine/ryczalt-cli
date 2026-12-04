package archive

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

// A file that is not JSON may still hold the key, so the upload check looks
// for the name of the field too.
func TestSessionKeys(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"2026-02/.ksef/meta.json": `{"invoice_number":"A","aes_key_hex":"00"}`,
		"2026-01/.ksef/meta.json": `{"invoice_number":"B"} "aes_key_hex"`,
		"2026-03/.ksef/meta.json": `{"invoice_number":"C","ksef_number":"K"}`,
		"2026-03/meta.json":       `{"aes_key_hex":"00"}`,

		// the upload copies these too: the root, a folder inside the archive,
		// a copy of a month folder
		".ksef/meta.json":                           `{"invoice_number":"D","aes_key_hex":"00"}`,
		"old/2026-04/.ksef/meta.json":               `{"invoice_number":"E","aes_key_hex":"00"}`,
		"2026-10 copy/.ksef/meta.json":              `{"invoice_number":"F","aes_key_hex":"00"}`,
		".stversions/2026-02/.ksef/meta.json":       `{"aes_key_hex":"00"}`,
		"2026-05/x.sync-conflict-1/.ksef/meta.json": `{"aes_key_hex":"00"}`,
	})

	elsewhere := archivetest.WriteTree(t, map[string]string{".ksef/meta.json": `{"aes_key_hex":"00"}`})
	if err := os.Symlink(elsewhere, filepath.Join(root, "2026-06")); err != nil {
		t.Fatal(err)
	}

	got, err := SessionKeys(root)

	// the files of the upload that hold a key, by name: the month folders, the
	// three outside them, and the symlinked month; not the two the upload skips
	want := []string{
		sessionKeyText(".ksef/meta.json"),
		sessionKeyText("2026-01/.ksef/meta.json"),
		sessionKeyText("2026-02/.ksef/meta.json"),
		sessionKeyText("2026-06/.ksef/meta.json"),
		sessionKeyText("2026-10 copy/.ksef/meta.json"),
		sessionKeyText("old/2026-04/.ksef/meta.json"),
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
}

// A month folder that is a symlink to a folder inside the archive reaches the
// same file the walk of the root has found; it is listed once.
func TestSessionKeysSymlinkInsideRoot(t *testing.T) {
	root := archivetest.WriteTree(t, map[string]string{
		"old/.ksef/meta.json": `{"aes_key_hex":"00"}`,
	})

	if err := os.Symlink(filepath.Join(root, "old"), filepath.Join(root, "2026-06")); err != nil {
		t.Fatal(err)
	}

	got, err := SessionKeys(root)

	// one file, one line; the walk of the root names it first
	want := []string{sessionKeyText("old/.ksef/meta.json")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q %v, want %q", got, err, want)
	}
}
