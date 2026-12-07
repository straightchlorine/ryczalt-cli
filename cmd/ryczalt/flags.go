package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// yesFlag declares --yes and -y on flags: the answer to every question the
// command would ask before it deletes something.
func yesFlag(flags *flag.FlagSet) *bool {
	const help = "answer yes to the question before a deletion"

	yes := flags.Bool("yes", false, help)
	flags.BoolVar(yes, "y", false, "short for --yes")

	return yes
}

// confirm asks question on w and reads one line from in. It is true without
// asking when yes is set. Only "y" or "yes", in any case, is a yes: anything
// else, an empty line and the end of input included, is a no.
func confirm(w io.Writer, in io.Reader, question string, yes bool) (bool, error) {
	if yes {
		return true, nil
	}

	if _, err := fmt.Fprint(w, question+" [y/N] "); err != nil {
		return false, err
	}

	// one byte at a time, so that nothing after the line is taken from in
	var line []byte
	buf := make([]byte, 1)
	for {
		n, err := in.Read(buf)
		if n > 0 && buf[0] == '\n' {
			break
		}
		if n > 0 {
			line = append(line, buf[0])
		}

		// no answer at all: end the prompt's line, so the next message starts on its own
		if errors.Is(err, io.EOF) {
			if len(line) == 0 {
				_, _ = fmt.Fprintln(w)
			}

			break
		}
		if err != nil {
			return false, err
		}
	}

	answer := strings.ToLower(strings.TrimSpace(string(line)))

	return answer == "y" || answer == "yes", nil
}

// errNoTerminal is the error of confirmDelete when there is nobody to ask.
var errNoTerminal = errors.New("no terminal to ask on")

// stdinIsTerminal says whether stdin is a terminal; tests replace it. /dev/null
// is a character device too, and is what cron and systemd give a job, so it
// does not count.
var stdinIsTerminal = func() bool {
	fi, err := os.Stdin.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}

	null, err := os.Stat(os.DevNull)

	return err != nil || !os.SameFile(fi, null)
}

// confirmDelete asks on stderr, and reads stdin, whether to go on with a
// deletion. Without yes and without a terminal there is nobody to ask, and it
// returns errNoTerminal.
func confirmDelete(question string, yes bool) (bool, error) {
	if !yes && !stdinIsTerminal() {
		return false, errNoTerminal
	}

	return confirm(os.Stderr, os.Stdin, question, yes)
}

// commandFlags is a flag set for the command name with -c, which every
// command that reads the config takes. The name must be in helps: parseFlags prints that
// command's help from it.
func commandFlags(name string) (flags *flag.FlagSet, cfgFlag *string) {
	flags = flag.NewFlagSet(name, flag.ContinueOnError)

	return flags, flags.String("c", "", "read this `CONFIG` file instead of the default one")
}

// todayFlag declares --today on flags. The function it returns, called after
// parseFlags, gives the day the flag names, or today in Warsaw without it;
// help is the flag's usage text and example the date its error shows.
func todayFlag(flags *flag.FlagSet, help, example string) func() (time.Time, error) {
	value := flags.String("today", "", help)

	return func() (time.Time, error) {
		if *value == "" && !flagSet(flags, "today") {
			return todayWarsaw(), nil
		}

		t, err := time.Parse(time.DateOnly, *value)
		if err != nil {
			return time.Time{}, usagef("--today wants a date like %s, got %q", example, *value)
		}

		return t, nil
	}
}

// flagSet says whether name was given on the command line, even with an empty
// value.
func flagSet(flags *flag.FlagSet, name string) bool {
	given := false
	flags.Visit(func(f *flag.Flag) { given = given || f.Name == name })

	return given
}

// yearArg matches a YEAR argument: four digits, starting with 20.
var yearArg = regexp.MustCompile(`^20\d\d$`)

// parseYear is the year when args is one YEAR argument, such as 2026.
func parseYear(args []string) (year int, ok bool) {
	if len(args) != 1 || !yearArg.MatchString(args[0]) {
		return 0, false
	}

	year, _ = strconv.Atoi(args[0]) // yearArg has checked the digits

	return year, true
}

// parseFlags is flags.Parse that also takes flags after the arguments,
// as in "ryczalt paid 2026-10 --on 2026-11-18"; "--" ends the flags.
func parseFlags(flags *flag.FlagSet, args []string) error {
	// Errors are printed once, by main. The flag package would print the usage on any
	// error as well as on -h, so it prints nothing; -h gets the help below.
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}

	var positional []string
	for {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				printUsage(os.Stdout, helpText(flags.Name(), flags))

				return err
			}

			return fmt.Errorf("%w (%s)", err, usageHint(flags.Name()))
		}

		// Parse swallows the "--" that ends the flags, so it shows only as the
		// last argument it consumed
		rest := flags.Args()
		if consumed := len(args) - len(rest); consumed > 0 && args[consumed-1] == "--" {
			positional = append(positional, rest...)
			break
		}

		args = rest
		if len(args) == 0 {
			break
		}

		positional, args = append(positional, args[0]), args[1:]
	}

	return flags.Parse(append([]string{"--"}, positional...))
}
