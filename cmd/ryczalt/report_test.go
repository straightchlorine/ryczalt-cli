package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestTagWidth(t *testing.T) {
	// not a terminal, so no colour codes
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })

	cases := map[string]string{"OK": "[  OK  ]", "WARN": "[ WARN ]", "FAIL": "[ FAIL ]", "SKIPPED": "[SKIPPED]"}

	for word, want := range cases {
		if got := tag(f, yellow, word); got != want {
			t.Errorf("tag(%q) = %q, want %q", word, got, want)
		}
	}
}

func TestColourHelp(t *testing.T) {
	ansi := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	addLine := "ryczalt add [-c CONFIG] [--month YYYY-MM] [--move|-m] [--yes|-y] FILE..."

	if got := colourHelp(usage, false); got != usage {
		t.Errorf("colourHelp off changed the text")
	}

	coloured := colourHelp(usage, true)
	if got := ansi.ReplaceAllString(coloured, ""); got != usage {
		t.Errorf("stripping the codes does not give the text back")
	}

	cases := map[string]string{
		"heading":    "\x1b[1mSubcommands:\x1b[0m",
		"usage":      "\x1b[1mUsage:\x1b[0m \x1b[1mryczalt init\x1b[0m",
		"flag":       "[\x1b[36m--yes\x1b[0m|\x1b[36m-y\x1b[0m]",
		"subcommand": "  \x1b[1;36madd\x1b[0m ",
		"synopsis":   "\x1b[1mryczalt add\x1b[0m [\x1b[36m-c\x1b[0m CONFIG]",
	}

	for name, want := range cases {
		if !strings.Contains(coloured, want) {
			t.Errorf("%s: %q not in the coloured usage", name, want)
		}
	}

	if !strings.Contains(usage, addLine) {
		t.Errorf("the usage text has no add synopsis")
	}
}

// Stripping the colour codes from any help text gives the plain text back, and a
// description line that starts with the program's name is not taken for a synopsis.
func TestColourHelpEveryCommand(t *testing.T) {
	ansi := regexp.MustCompile(`\x1b\[[0-9;]*m`)

	texts := map[string]string{"global": usage}
	for _, c := range helpableCommands(t) {
		texts[c] = helpOf(t, c)
	}

	for name, text := range texts {
		coloured := colourHelp(text, true)

		if got := ansi.ReplaceAllString(coloured, ""); got != text {
			t.Errorf("%s: stripping the codes does not give the text back", name)
		}
		if name != "global" && !strings.Contains(coloured, "\x1b[1mUsage:\x1b[0m \x1b[1mryczalt "+name) {
			t.Errorf("%s: the synopsis is not bold", name)
		}
	}

	prose := "ryczalt; none means zus\nryczalt year [-c CONFIG]"
	if got := colourHelp(prose, true); strings.HasPrefix(got, "\x1b") || !strings.Contains(got, "\n\x1b[1mryczalt year\x1b[0m [") {
		t.Errorf("colourHelp(%q) = %q", prose, got)
	}

	flagList := colourHelp("Flags:\n  --move, -m  move the files\n  -c CONFIG  the file\n", true)
	for _, want := range []string{"  \x1b[36m--move\x1b[0m, \x1b[36m-m\x1b[0m  move", "  \x1b[36m-c\x1b[0m CONFIG  the", "\x1b[1mFlags:\x1b[0m"} {
		if !strings.Contains(flagList, want) {
			t.Errorf("%q not in the coloured flag list %q", want, flagList)
		}
	}

	footer := colourHelp("Config: -c FILE\nExit codes: 0 done\nDocs: https://x\n", true)
	for _, h := range []string{"Config:", "Exit codes:", "Docs:"} {
		if !strings.Contains(footer, "\x1b[1m"+h+"\x1b[0m") {
			t.Errorf("%s is not bold in %q", h, footer)
		}
	}
}
