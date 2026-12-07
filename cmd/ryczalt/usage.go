package main

import (
	"flag"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// commandHelp is what every help text of one command is built from: its synopsis lines
// and the lines that explain its arguments. The global help, the command's own -h and the
// usage errors all read this table, so they cannot drift apart.
type commandHelp struct {
	name     string
	synopsis []string // each line starts with "ryczalt"
	extra    []string
}

const yearDefault = "YEAR defaults to last year until 31 May, then this year."

// helps is in the order of the global help, which is the order of the subcommand list.
var helps = []commandHelp{
	{
		name:     "init",
		synopsis: []string{"ryczalt init [-c CONFIG] [ARCHIVE]"},
		extra:    []string{"ARCHIVE is the folder of YYYY-MM invoice folders (default ~/invoices)."},
	},
	{
		name:     "new",
		synopsis: []string{"ryczalt new [-c CONFIG] [--date DATE] [--number NUMBER] [MONTH]"},
		extra: []string{
			"MONTH is the month of work (default last month); the invoice goes to the",
			"folder of the issue month.",
		},
	},
	{
		name:     "add",
		synopsis: []string{"ryczalt add [-c CONFIG] [--month YYYY-MM] [--move|-m] [--yes|-y] FILE..."},
	},
	{
		name:     "send",
		synopsis: []string{"ryczalt send [-c CONFIG] [--yes|-y] [MONTH]"},
		extra:    []string{"MONTH is the month of work; by default the one invoice not yet in KSeF."},
	},
	{
		name:     "sync",
		synopsis: []string{"ryczalt sync [-c CONFIG] [--delete] [--dry-run] [--yes|-y]"},
	},
	{
		name:     "status",
		synopsis: []string{"ryczalt status [-c CONFIG] [--year YEAR] [--today DATE]"},
	},
	{
		name: "paid",
		synopsis: []string{
			"ryczalt paid [-c CONFIG] [--on DATE | --on-due] PERIOD [KIND [AMOUNT]]",
			"ryczalt paid [-c CONFIG] --list [YEAR]",
		},
		extra: []string{
			"PERIOD is a month (2026-10) or a range (2026-01..2026-10).",
			"KIND is zus (social, health and FP/FS at the amounts due), social, health,",
			"fpfs or ryczalt; none means zus and ryczalt. AMOUNT overrides the amount due.",
		},
	},
	{
		name:     "void",
		synopsis: []string{"ryczalt void [-c CONFIG] ID..."},
		extra:    []string{"ID is a payment id from ryczalt paid --list."},
	},
	{
		name:     "year",
		synopsis: []string{"ryczalt year [-c CONFIG] [--today DATE] [YEAR]"},
		extra:    []string{yearDefault},
	},
	{
		name:     "ewid",
		synopsis: []string{"ryczalt ewid [-c CONFIG] [--csv | --jpk [--correction]] [YEAR]"},
		extra:    []string{yearDefault},
	},
	{
		name:     "forms",
		synopsis: []string{"ryczalt forms [-c CONFIG] [--today DATE] [YEAR]"},
		extra:    []string{yearDefault},
	},
	{
		name:     "check",
		synopsis: []string{"ryczalt check [-c CONFIG]"},
	},
	{
		name:     "rules",
		synopsis: []string{"ryczalt rules [YEAR]"},
		extra:    []string{"YEAR defaults to this year."},
	},
	{
		name:     "version",
		synopsis: []string{"ryczalt version"},
	},
	{
		name:     "help",
		synopsis: []string{"ryczalt help [CMD]"},
		extra:    []string{"CMD is a subcommand; without one, this is the help of all of them."},
	},
}

// usage is the global help: every synopsis from helps, then the subcommand list.
var usage = globalUsage()

// helpFor is the entry of helps for the command name.
func helpFor(name string) (commandHelp, bool) {
	i := slices.IndexFunc(helps, func(h commandHelp) bool { return h.name == name })
	if i < 0 {
		return commandHelp{}, false
	}

	return helps[i], true
}

// synopsisBlock is lines under a "Usage:" label, each line below the first lined up with
// the first.
func synopsisBlock(lines []string) string {
	return "Usage: " + strings.Join(lines, "\n       ") + "\n"
}

func globalUsage() string {
	var lines []string
	for _, h := range helps {
		lines = append(lines, h.synopsis...)
	}

	return synopsisBlock(append(lines, "ryczalt -h")) + subcommands
}

// usageHint is the synopsis of a command for the end of an error message.
func usageHint(name string) string {
	h, ok := helpFor(name)
	if !ok {
		return "usage: ryczalt " + name
	}

	return "usage: " + strings.Join(h.synopsis, "; ")
}

// usageErr is a usage error that says what was wrong, then shows the synopsis of the command.
func usageErr(name, format string, a ...any) error {
	return usagef("%s (%s)", fmt.Sprintf(format, a...), usageHint(name))
}

// helpWidth is the width a help text is wrapped to.
const helpWidth = 80

// helpText is what the command name prints for -h: its synopsis, the lines about its
// arguments, then the flags it registered on flags (nil when it has none).
func helpText(name string, flags *flag.FlagSet) string {
	h, ok := helpFor(name)
	if !ok {
		return "Usage: ryczalt " + name + "\n"
	}

	var b strings.Builder
	b.WriteString(synopsisBlock(h.synopsis))

	for _, l := range h.extra {
		b.WriteString(l + "\n")
	}

	if flags != nil {
		if lines := flagLines(flags); len(lines) > 0 {
			b.WriteString("\nFlags:\n" + strings.Join(lines, "\n") + "\n")
		}
	}

	return b.String()
}

// aliasHelp is the help text of a one-letter flag that repeats a long one.
var aliasHelp = regexp.MustCompile(`^short for --([-a-z]+)$`)

// flagLines lists the flags of flags the way the program writes them in its synopsis:
// --name, or -c for one letter, an alias after the long name (--move, -m), the value's
// placeholder from the backquotes of its help, then the help, wrapped under its own column.
func flagLines(flags *flag.FlagSet) []string {
	aliases := map[string][]string{}

	var shown []*flag.Flag
	flags.VisitAll(func(f *flag.Flag) {
		if m := aliasHelp.FindStringSubmatch(f.Usage); m != nil {
			aliases[m[1]] = append(aliases[m[1]], dashed(f.Name))
			return
		}

		shown = append(shown, f)
	})

	names := make([]string, len(shown))
	width := 0

	for i, f := range shown {
		placeholder, _ := flag.UnquoteUsage(f)
		names[i] = dashed(f.Name)

		if placeholder != "" {
			names[i] += " " + placeholder
		}
		for _, a := range aliases[f.Name] {
			names[i] += ", " + a
		}

		width = max(width, len(names[i]))
	}

	var lines []string
	for i, f := range shown {
		_, help := flag.UnquoteUsage(f)
		wrapped := wrapWords(help, helpWidth-4-width)

		lines = append(lines, fmt.Sprintf("  %-*s  %s", width, names[i], wrapped[0]))
		for _, w := range wrapped[1:] {
			lines = append(lines, strings.Repeat(" ", width+4)+w)
		}
	}

	return lines
}

// dashed is a flag's name as the user types it: --name, or -c for one letter.
func dashed(name string) string {
	if len(name) == 1 {
		return "-" + name
	}

	return "--" + name
}

// wrapWords breaks text into lines of at most width characters, at spaces. A word longer
// than width stays whole on a line of its own.
func wrapWords(text string, width int) []string {
	var lines []string
	line := ""

	for _, w := range strings.Fields(text) {
		if line != "" && len(line)+1+len(w) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}

		line += w
	}

	return append(lines, line)
}
