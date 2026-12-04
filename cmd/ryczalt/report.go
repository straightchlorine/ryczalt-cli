package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/finding"
)

const (
	bold, dim                = "1", "2"
	red, green, yellow, cyan = "31", "32", "33", "36"
)

// report collects output and writes it in one go, so a failed write (a
// closed pipe, a full disk) is returned once instead of lost line by line.
type report struct {
	out *os.File // where it goes; also decides colours
	b   strings.Builder
}

func newReport(f *os.File) *report { return &report{out: f} }

func (r *report) Write(p []byte) (int, error)    { return r.b.Write(p) }
func (r *report) printf(format string, a ...any) { fmt.Fprintf(&r.b, format, a...) }
func (r *report) println(a ...any)               { fmt.Fprintln(&r.b, a...) }

func (r *report) flush() error {
	_, err := r.out.WriteString(r.b.String())
	r.b.Reset()
	return err
}

func isTerminal(w io.Writer) bool {
	if r, ok := w.(*report); ok {
		w = r.out
	}

	f, ok := w.(*os.File)
	if !ok {
		return false
	}

	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// shortDay is a day as "Fri 2026-11-20".
func shortDay(t time.Time) string { return t.Weekday().String()[:3] + " " + t.Format(time.DateOnly) }

// colours says whether w is a terminal that takes ANSI codes.
// NO_COLOR and TERM=dumb switch them off.
func colours(w io.Writer) bool {
	return isTerminal(w) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" &&
		// the old Windows console prints the codes instead of colours
		(runtime.GOOS != "windows" || os.Getenv("WT_SESSION") != "")
}

func paint(w io.Writer, colour, s string) string {
	if !colours(w) {
		return s
	}
	return "\x1b[" + colour + "m" + s + "\x1b[0m"
}

// tag is a status tag of fixed width: [  OK  ], [ WARN ], [ FAIL ], [ INFO ].
func tag(w io.Writer, colour, word string) string {
	pad := max(0, 6-len(word))
	return paint(w, colour, "["+strings.Repeat(" ", pad/2)+word+strings.Repeat(" ", pad-pad/2)+"]")
}

// withNote puts a dim note after a line, when there is one.
func withNote(w io.Writer, line, note string) string {
	if note == "" {
		return line
	}

	return line + "  " + paint(w, dim, note)
}

// printRow writes one figure on a line: label, value, note. The label is padded to width,
// and the value to 13 before it is coloured, so the numbers end in one column. A label
// that starts with "- ", "= " or "+ " is indented, inside the width.
func printRow(w *report, width int, label, value, note string, loud bool) {
	v := fmt.Sprintf("%13s", value)
	if loud {
		v = paint(w, bold, v)
	}

	indent := ""
	if strings.HasPrefix(label, "- ") || strings.HasPrefix(label, "= ") || strings.HasPrefix(label, "+ ") {
		indent = "  "
	}

	line := "  " + indent + paint(w, cyan, fmt.Sprintf("%-*s", width-len(indent), label)) + v

	w.println(withNote(w, line, note))
}

// printTable prints rows in aligned columns, as many as the first row has.
// right marks the columns of numbers, which are right-aligned. colour paints a cell after
// it is padded, so the codes do not upset the alignment.
func printTable(w *report, rows [][]string, right []bool, colour func(row, col int) string) {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}

	for r, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			pad := strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell))
			if right[i] {
				cell = pad + cell
			} else if i < len(row)-1 {
				cell += pad
			}

			if c := colour(r, i); c != "" {
				cell = paint(w, c, cell)
			}

			cells[i] = cell
		}

		w.println(strings.TrimRight(strings.Join(cells, "  "), " "))
	}
}

// printFindings writes the findings whose level is in levels, one tag per group with its
// texts below. A group is tagged WARN when any of its findings is not Info, else INFO.
// It returns whether any group got WARN.
func printFindings(w *report, fs []finding.Finding, levels ...finding.Level) (warned bool) {
	var groups []string
	byGroup := map[string][]finding.Finding{}
	for _, f := range fs {
		if !slices.Contains(levels, f.Level) {
			continue
		}

		if _, ok := byGroup[f.Group]; !ok {
			groups = append(groups, f.Group)
		}
		byGroup[f.Group] = append(byGroup[f.Group], f)
	}

	for _, g := range groups {
		warn := slices.ContainsFunc(
			byGroup[g],
			func(f finding.Finding) bool { return f.Level != finding.Info },
		)

		t := tag(w, cyan, "INFO")
		if warn {
			t, warned = tag(w, yellow, "WARN"), true
		}

		w.println(t, g)
		for _, f := range byGroup[g] {
			w.println("        ", f.Text)
		}
	}

	return warned
}
