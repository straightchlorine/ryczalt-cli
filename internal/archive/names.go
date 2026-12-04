package archive

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// monthFolder matches the name of a month folder of the archive.
var monthFolder = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// IsMonthFolder says whether name is the name of a month folder, YYYY-MM.
func IsMonthFolder(name string) bool { return monthFolder.MatchString(name) }

// ksefStart is the first day KSeF is mandatory for every taxpayer. check asks
// for no KSeF number on an invoice issued before it.
var ksefStart = time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

// DraftName is the name of the Invoify draft in a month folder.
const DraftName = "invoice.json"

// ksefXMLPrefix starts the name of every XML file send has ksef-cli write.
const ksefXMLPrefix = "ksef-"

// unsafeName matches a character that ksef-cli replaces with "-" in a file name.
var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// KSeFXMLName is the name of the file send has ksef-cli write for an invoice.
func KSeFXMLName(number string) string {
	return ksefXMLPrefix + unsafeName.ReplaceAllString(number, "-") + ".xml"
}

// isKSeFXML says whether the file at source has the name of an XML that send
// had ksef-cli write.
func isKSeFXML(source string) bool {
	return strings.HasPrefix(filepath.Base(source), ksefXMLPrefix)
}

// isKSeFMeta says whether path is a .ksef/meta.json.
func isKSeFMeta(path string) bool {
	return filepath.Base(path) == "meta.json" && filepath.Base(filepath.Dir(path)) == ".ksef"
}

// receiptName is the receipt that belongs to an invoice file: ksef-NUMBER.xml
// has ksef-NUMBER.upo.xml.
func receiptName(xmlFile string) string {
	return strings.TrimSuffix(xmlFile, ".xml") + ".upo.xml"
}

// KSeFReceiptName is the receipt file for the invoice send wrote as KSeFXMLName.
func KSeFReceiptName(number string) string { return receiptName(KSeFXMLName(number)) }

// monthDir is one YYYY-MM folder of an archive.
type monthDir struct {
	name string // YYYY-MM
	dir  string // where its files are, with a symlink followed
	err  error  // the folder could not be resolved; dir is empty
}

// monthDirs lists the YYYY-MM folders under root, oldest first. A month
// folder may be a symlink to elsewhere, which WalkDir does not follow: dir is
// the place it points to. A month folder that cannot be resolved, such as a
// dangling symlink, is returned with err set; a name that is not a directory is
// left out.
func monthDirs(root string) ([]monthDir, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	var months []monthDir
	for _, e := range entries {
		if !monthFolder.MatchString(e.Name()) {
			continue
		}

		dir, err := filepath.EvalSymlinks(filepath.Join(root, e.Name()))
		if err != nil {
			months = append(months, monthDir{name: e.Name(), err: err})
			continue
		}

		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}

		months = append(months, monthDir{name: e.Name(), dir: dir})
	}

	return months, nil
}
