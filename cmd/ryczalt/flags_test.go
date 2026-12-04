package main

import (
	"errors"
	"flag"
	"io"
	"strings"
	"testing"
	"time"
)

func TestParseFlags(t *testing.T) {
	flags := flag.NewFlagSet("x", flag.ContinueOnError)
	on := flags.String("on", "", "")
	due := flags.Bool("on-due", false, "")
	if err := parseFlags(flags, []string{"2026-10", "--on", "2026-11-18", "zus", "--on-due"}); err != nil {
		t.Fatal(err)
	}

	if *on != "2026-11-18" || !*due || strings.Join(flags.Args(), " ") != "2026-10 zus" {
		t.Errorf("on=%q due=%v args=%q", *on, *due, flags.Args())
	}

	flags = flag.NewFlagSet("x", flag.ContinueOnError)
	flags.Bool("v", false, "")
	if err := parseFlags(flags, []string{"a", "--", "-v"}); err != nil || strings.Join(flags.Args(), " ") != "a -v" {
		t.Errorf("after --: %q %v", flags.Args(), err)
	}
}

// "--" at the start, or right after the flags, ends them: what follows is
// arguments, even when it looks like a flag.
func TestParseFlagsLeadingDashes(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--", "-b.pdf"}, "-b.pdf"},
		{[]string{"--", "-b.pdf", "c.pdf"}, "-b.pdf c.pdf"},
		{[]string{"-v", "--", "-b.pdf"}, "-b.pdf"},
		{[]string{"a", "-v", "--", "-b.pdf"}, "a -b.pdf"},

		// a later argument that looks like a flag is an argument too
		{[]string{"--", "-b.pdf", "-v"}, "-b.pdf -v"},
		{[]string{"a", "--", "-b.pdf", "-v"}, "a -b.pdf -v"},
	}
	for _, c := range cases {
		flags := flag.NewFlagSet("x", flag.ContinueOnError)
		v := flags.Bool("v", false, "")

		if err := parseFlags(flags, c.args); err != nil || strings.Join(flags.Args(), " ") != c.want {
			t.Errorf("%q: got %q, %v, want %q", c.args, flags.Args(), err, c.want)
		}
		if *v && strings.Contains(c.want, "-v") {
			t.Errorf("%q: -v after -- was read as a flag", c.args)
		}
	}
}

func TestParseYear(t *testing.T) {
	cases := map[string]int{"2026": 2026, "2099": 2099}
	for args, want := range cases {
		if got, ok := parseYear([]string{args}); !ok || got != want {
			t.Errorf("%s: got %d %v", args, got, ok)
		}
	}

	bad := [][]string{nil, {"26"}, {"1999"}, {"2026-10"}, {"2026", "2027"}}
	for _, args := range bad {
		if got, ok := parseYear(args); ok {
			t.Errorf("%q: got %d, want no year", args, got)
		}
	}
}

func TestTodayFlag(t *testing.T) {
	oldClock := clock
	clock = func() time.Time { return time.Date(2026, 12, 1, 23, 30, 0, 0, time.UTC) }
	t.Cleanup(func() { clock = oldClock })

	cases := map[string]string{"": "2026-12-02", "--today=2027-03-01": "2027-03-01"}
	for args, want := range cases {
		flags := flag.NewFlagSet("x", flag.ContinueOnError)
		todayOf := todayFlag(flags, "pretend", "2027-03-01")
		if err := parseFlags(flags, strings.Fields(args)); err != nil {
			t.Fatal(err)
		}

		if got, err := todayOf(); err != nil || got.Format(time.DateOnly) != want {
			t.Errorf("%q: got %v %v, want %s", args, got, err, want)
		}
	}

	// an empty value that was given is not the same as no flag
	flags := flag.NewFlagSet("x", flag.ContinueOnError)
	todayOf := todayFlag(flags, "pretend", "2027-03-01")
	if err := parseFlags(flags, []string{"--today="}); err != nil {
		t.Fatal(err)
	}

	var exit exitError
	if _, err := todayOf(); !errors.As(err, &exit) || exit.code != 2 ||
		err.Error() != `--today wants a date like 2027-03-01, got ""` {
		t.Errorf("empty --today: %v", err)
	}

	flags = flag.NewFlagSet("x", flag.ContinueOnError)
	todayOf = todayFlag(flags, "pretend", "2027-03-01")
	if err := parseFlags(flags, []string{"--today", "tomorrow"}); err != nil {
		t.Fatal(err)
	}

	_, err := todayOf()
	if !errors.As(err, &exit) || exit.code != 2 ||
		err.Error() != `--today wants a date like 2027-03-01, got "tomorrow"` {
		t.Errorf("got %v", err)
	}
}

// confirm asks unless yes is set, and only "y" or "yes" in any case is a yes.
func TestConfirm(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		yes       bool
		want      bool
		wantAsked bool
		// no answer at all ends the prompt's line
		wantNewline bool
	}{
		{name: "yes flag", yes: true, want: true},
		{name: "y", in: "y\n", want: true, wantAsked: true},
		{name: "yes in capitals and spaces", in: "  YES \n", want: true, wantAsked: true},
		{name: "n", in: "n\n", wantAsked: true},
		{name: "empty line", in: "\n", wantAsked: true},
		{name: "something else", in: "yep\n", wantAsked: true},
		{name: "end of input", wantAsked: true, wantNewline: true},
		{name: "answer without a newline", in: "y", want: true, wantAsked: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var asked strings.Builder

			got, err := confirm(&asked, strings.NewReader(c.in), "remove it?", c.yes)
			if err != nil || got != c.want {
				t.Errorf("got %v, %v, want %v", got, err, c.want)
			}

			wantOut := ""
			if c.wantAsked {
				wantOut = "remove it? [y/N] "
			}
			if c.wantNewline {
				wantOut += "\n"
			}
			if asked.String() != wantOut {
				t.Errorf("wrote %q, want %q", asked.String(), wantOut)
			}
		})
	}
}

// confirm takes one line from its input and leaves the rest for the next question.
func TestConfirmReadsOneLine(t *testing.T) {
	in := strings.NewReader("y\nn\n")

	first, _ := confirm(io.Discard, in, "first?", false)
	second, _ := confirm(io.Discard, in, "second?", false)

	if !first || second {
		t.Errorf("got %v and %v, want true and false", first, second)
	}
}

// Without --yes and without a terminal there is nobody to ask.
func TestConfirmDeleteWithoutTerminal(t *testing.T) {
	withStdin(t, "y\n", false)

	if _, err := confirmDelete("remove it?", false); !errors.Is(err, errNoTerminal) {
		t.Errorf("without a terminal: %v", err)
	}

	if got, err := confirmDelete("remove it?", true); err != nil || !got {
		t.Errorf("with --yes: %v, %v", got, err)
	}
}

// --yes has the short form -y.
func TestYesFlag(t *testing.T) {
	cases := []string{"--yes", "-y"}
	for _, arg := range cases {
		flags := flag.NewFlagSet("x", flag.ContinueOnError)
		yes := yesFlag(flags)

		if err := parseFlags(flags, []string{arg}); err != nil || !*yes {
			t.Errorf("%s: %v %v", arg, *yes, err)
		}
	}
}
