package archive

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// sessionKeyText is how a .ksef/meta.json with a session key is reported.
func sessionKeyText(rel string) string {
	return rel + ": KSeF session key in clear text; delete aes_key_hex and aes_iv_hex"
}

// holdsSessionKey says whether the bytes of a .ksef/meta.json hold a KSeF
// session key in clear text. A file that is not JSON may still hold the key.
func holdsSessionKey(b []byte) bool {
	var m struct{ Aes_key_hex string }

	return (json.Unmarshal(b, &m) != nil && bytes.Contains(b, []byte("aes_key_hex"))) || m.Aes_key_hex != ""
}

// uploadSkips says whether the upload leaves out the file or folder with this
// name. It mirrors the .stversions and sync-conflict entries of syncExcludes in
// cmd/ryczalt/r2.go.
func uploadSkips(name string) bool {
	return name == ".stversions" || strings.Contains(name, ".sync-conflict-")
}

// SessionKeys returns one report line for each .ksef/meta.json under root that
// holds a KSeF session key in clear text, sorted, except where the upload leaves
// it out. The upload copies the whole archive, so a key left in it would be
// uploaded. It reads only those files, so an unreadable invoice cannot block the
// check.
func SessionKeys(root string) ([]string, error) {
	months, err := monthDirs(root)
	if err != nil {
		return nil, err
	}

	// the walk of a folder does not follow a symlink, not even the root
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}

	found := map[string]string{} // real path to report, so a file is listed once
	if err := keyFiles(real, "", true, found); err != nil {
		return nil, err
	}

	// a month folder is walked where it really is, which a symlink may move
	// out of the root
	for _, m := range months {
		if m.err != nil {
			return nil, m.err
		}

		if err := keyFiles(m.dir, m.name, false, found); err != nil {
			return nil, err
		}
	}

	files := slices.Sorted(maps.Values(found))

	return files, nil
}

// keyFiles adds to found, by path, the report of every .ksef/meta.json under
// dir that holds a session key, named as under prefix; a path already there
// keeps its first report. With top set, the month folders directly under dir
// are left to the caller.
func keyFiles(dir, prefix string, top bool, found map[string]string) error {
	return filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if e.IsDir() {
			month := top && filepath.Dir(path) == dir && IsMonthFolder(e.Name())
			if path != dir && (uploadSkips(e.Name()) || month) {
				return filepath.SkipDir
			}

			return nil
		}

		if !isKSeFMeta(path) {
			return nil
		}

		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		if _, seen := found[path]; !seen && holdsSessionKey(b) {
			r, _ := filepath.Rel(dir, path)
			found[path] = sessionKeyText(filepath.Join(prefix, r))
		}

		return nil
	})
}
