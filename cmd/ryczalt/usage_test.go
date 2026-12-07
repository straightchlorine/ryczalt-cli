package main

import (
	"errors"
	"flag"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// execOut runs the program with args and returns what it wrote to stdout and stderr, and
// its exit code.
func execOut(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()

	outF, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}

	errF, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}

	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outF, errF
	code = execute(args)
	os.Stdout, os.Stderr = oldOut, oldErr

	_ = outF.Close()
	_ = errF.Close()

	o, _ := os.ReadFile(outF.Name())
	e, _ := os.ReadFile(errF.Name())

	return string(o), string(e), code
}

// helpableCommands are the subcommands that have a help of their own, help included.
func helpableCommands(t *testing.T) []string {
	t.Helper()

	var names []string
	for _, c := range commands {
		names = append(names, c.name)
	}

	return append(names, "help")
}

// helpOf is what the command prints for -h, which must be on stdout with exit 0.
func helpOf(t *testing.T, name string) string {
	t.Helper()

	stdout, stderr, code := execOut(t, name, "-h")
	if code != 0 || stderr != "" {
		t.Fatalf("%s -h: exit %d, stderr %q", name, code, stderr)
	}

	return stdout
}

func TestHelpOfEveryCommand(t *testing.T) {
	for _, name := range helpableCommands(t) {
		h, ok := helpFor(name)
		if !ok {
			t.Fatalf("%s has no entry in helps", name)
		}

		for _, flagName := range []string{"-h", "--help"} {
			stdout, stderr, code := execOut(t, name, flagName)

			if code != 0 || stderr != "" {
				t.Errorf("%s %s: exit %d, stderr %q", name, flagName, code, stderr)
			}
			if !strings.HasPrefix(stdout, "Usage: "+h.synopsis[0]+"\n") {
				t.Errorf("%s %s does not start with its synopsis:\n%s", name, flagName, stdout)
			}
			if n := strings.Count(stdout, "Usage:"); n != 1 {
				t.Errorf("%s %s prints its usage %d times, want once", name, flagName, n)
			}
			if strings.Contains(stdout, "Usage of") || strings.Contains(stdout, "usage:") {
				t.Errorf("%s %s has a generic or lower-case usage:\n%s", name, flagName, stdout)
			}
		}
	}
}

func TestHelpLinesFitEightyColumns(t *testing.T) {
	texts := map[string]string{"global": usage}
	for _, name := range helpableCommands(t) {
		texts[name] = helpOf(t, name)
	}

	for name, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			if n := len([]rune(line)); n > 80 {
				t.Errorf("%s help has a line of %d columns: %q", name, n, line)
			}
		}
	}
}

func TestHelpCommandMatchesDashH(t *testing.T) {
	for _, name := range helpableCommands(t) {
		stdout, stderr, code := execOut(t, "help", name)

		if code != 0 || stderr != "" {
			t.Errorf("help %s: exit %d, stderr %q", name, code, stderr)
		}
		if want := helpOf(t, name); stdout != want {
			t.Errorf("help %s differs from %s -h:\n%s\nwant:\n%s", name, name, stdout, want)
		}
	}

	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}} {
		stdout, stderr, code := execOut(t, args...)

		if stdout != usage || stderr != "" || code != 0 {
			t.Errorf("%v: exit %d, stderr %q, stdout is not the global help", args, code, stderr)
		}
	}
}

func TestHelpErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"unknown command", []string{"help", "frobnicate"}, `unknown subcommand "frobnicate"`},
		{"two commands", []string{"help", "year", "ewid"}, "usage: ryczalt help [CMD]"},
		{"unknown subcommand", []string{"frobnicate"}, `unknown subcommand "frobnicate"`},
	}

	for _, c := range cases {
		stdout, stderr, code := execOut(t, c.args...)

		if code != 2 || stdout != "" || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want exit 2 and %q on stderr", c.name, code, stdout, stderr, c.want)
		}
	}
}

// ryczalt alone is ryczalt -h, as docs/commands.md says.
func TestNoArgumentsIsHelp(t *testing.T) {
	stdout, stderr, code := execOut(t)

	if code != 0 || stderr != "" || stdout != usage {
		t.Errorf("no arguments: exit %d, stderr %q, the stdout is the global help: %v", code, stderr, stdout == usage)
	}
}

func TestGlobalSynopsisMatchesEachCommand(t *testing.T) {
	for _, name := range helpableCommands(t) {
		h, _ := helpFor(name)

		for _, line := range h.synopsis {
			if !strings.Contains(usage, "ryczalt "+strings.TrimPrefix(line, "ryczalt ")+"\n") {
				t.Errorf("the global help does not have %q", line)
			}
		}

		own := helpOf(t, name)
		for _, line := range h.synopsis {
			if !strings.Contains(own, line+"\n") {
				t.Errorf("%s -h does not have %q", name, line)
			}
		}
	}

	if !strings.Contains(usage, "       ryczalt help [CMD]\n       ryczalt -h\n") {
		t.Error("the global help does not end its synopsis with help and -h")
	}
}

func TestUsageErrorsGoToStderrWithExit2(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"init", []string{"init", "a", "b"}},
		{"new", []string{"new", "a", "b"}},
		{"add", []string{"add"}},
		{"send", []string{"send", "a", "b"}},
		{"sync", []string{"sync", "x"}},
		{"status", []string{"status", "--nope"}},
		{"paid", []string{"paid"}},
		{"void", []string{"void"}},
		{"year", []string{"year", "1", "2"}},
		{"year bad", []string{"year", "nope"}},
		{"ewid", []string{"ewid", "--csv", "--jpk"}},
		{"forms", []string{"forms", "x", "y"}},
		{"check", []string{"check", "x"}},
		{"rules", []string{"rules", "1", "2"}},
		{"rules flag", []string{"rules", "-c", "x"}},
		{"version", []string{"version", "x"}},
		{"help", []string{"help", "a", "b"}},
	}

	for _, c := range cases {
		stdout, stderr, code := execOut(t, c.args...)
		cmd := c.args[0]

		if code != 2 || stdout != "" {
			t.Errorf("%s: exit %d, stdout %q, want exit 2 and nothing on stdout", c.name, code, stdout)
		}
		if !strings.HasPrefix(stderr, "Error: ") || !strings.Contains(stderr, "(usage: "+synopsisOf(t, cmd)) {
			t.Errorf("%s: stderr %q has no synopsis in parentheses", c.name, stderr)
		}
		if strings.Count(stderr, "\n") != 1 {
			t.Errorf("%s: stderr %q is not one line", c.name, stderr)
		}
	}
}

// synopsisOf is the first synopsis line of a command, from its own -h.
func synopsisOf(t *testing.T, name string) string {
	t.Helper()

	first, _, _ := strings.Cut(helpOf(t, name), "\n")

	return strings.TrimPrefix(first, "Usage: ")
}

func TestUsageErrorSaysWhatWasWrongFirst(t *testing.T) {
	_, stderr, _ := execOut(t, "year", "1", "2")
	if !strings.HasPrefix(stderr, "Error: year takes at most one YEAR, like 2026, got") {
		t.Errorf("year: %q", stderr)
	}

	_, stderr, _ = execOut(t, "void")
	if want := "Error: void needs at least one payment ID, from ryczalt paid --list (usage: ryczalt void [-c CONFIG] ID...)\n"; stderr != want {
		t.Errorf("void: %q, want %q", stderr, want)
	}

	if err := usageErr("year", "x"); !strings.HasSuffix(err.Error(), "(usage: ryczalt year [-c CONFIG] [--today DATE] [YEAR])") {
		t.Errorf("usageErr = %q", err)
	}
}

func TestVersionRefusesArguments(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"-v"}, {"--version"}} {
		stdout, stderr, code := execOut(t, args...)

		if code != 0 || stderr != "" || stdout != version+"\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestFlagListWritesFlagsLikeTheSynopsis(t *testing.T) {
	flags := flag.NewFlagSet("x", flag.ContinueOnError)
	flags.String("c", "", "the `CONFIG` file")
	flags.Bool("move", false, "move the files")
	flags.Bool("m", false, "short for --move")
	flags.String("date", "", "issue `DATE` (default the 1st of the next month, or today if later, as a long line)")

	got := strings.Join(flagLines(flags), "\n")
	want := `  -c CONFIG    the CONFIG file
  --date DATE  issue DATE (default the 1st of the next month, or today if later,
               as a long line)
  --move, -m   move the files`

	if got != want {
		t.Errorf("flagLines:\n%s\nwant:\n%s", got, want)
	}
}

// No registered flag shows Go's own "string" placeholder, and every flag a command
// registers is listed in its help.
func TestHelpListsEveryFlag(t *testing.T) {
	synopsisFlag := regexp.MustCompile(`--?[a-z][-a-z]*`)

	for _, name := range helpableCommands(t) {
		h, _ := helpFor(name)
		text := helpOf(t, name)

		if strings.Contains(text, " string ") {
			t.Errorf("%s: a flag has no placeholder of its own:\n%s", name, text)
		}

		for _, f := range synopsisFlag.FindAllString(strings.Join(h.synopsis, " "), -1) {
			if f != "-h" && !strings.Contains(text, "\n  "+f) && !strings.Contains(text, ", "+f) {
				t.Errorf("%s: %s is in the synopsis but not in the flag list:\n%s", name, f, text)
			}
		}
	}
}

func TestHelpTableFollowsDispatch(t *testing.T) {
	var names []string
	for _, c := range commands {
		names = append(names, c.name)
	}

	var tabled []string
	for _, h := range helps {
		tabled = append(tabled, h.name)
	}

	if want := append(slices.Clone(names), "help"); !slices.Equal(tabled, want) {
		t.Errorf("helps are %v, want the commands and help: %v", tabled, want)
	}
}

func TestParseFlagsHelpIsNotAnUnknownFlag(t *testing.T) {
	flags, _ := commandFlags("year")

	err := parseFlags(flags, []string{"--bogus"})
	if err == nil || errors.Is(err, flag.ErrHelp) || !strings.Contains(err.Error(), "(usage: ryczalt year") {
		t.Errorf("an unknown flag gave %v", err)
	}
}
