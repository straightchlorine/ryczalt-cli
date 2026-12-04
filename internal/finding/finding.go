// Package finding holds what the program has to say about the archive: a
// finding with its level and group. It knows nothing about printing.
package finding

// Finding is something about the archive worth telling. A Warn finding may
// change the numbers and is shown by status. Check and Info findings are shown
// only by ryczalt check, as a warning or a note.
type Finding struct {
	Level Level  // how much it matters
	Group string // what it is about: archive, rates, payments, ...
	Text  string // what to tell
}

// Level says how much a finding matters.
type Level string

const (
	// Warn is a finding that may change the numbers.
	Warn Level = "warn"
	// Check is a finding that only the check command shows, as a warning.
	Check Level = "check"
	// Info is a finding that only the check command shows, as a note.
	Info Level = "info"
)

// AsWarnings returns the texts as Warn findings of one group.
func AsWarnings(group string, texts []string) []Finding {
	var out []Finding
	for _, t := range texts {
		out = append(out, Finding{Warn, group, t})
	}
	return out
}
