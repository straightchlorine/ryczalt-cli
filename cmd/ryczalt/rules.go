package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// cmdRules shows the figures a year's contributions are computed from, and the monthly contributions that follow.
func cmdRules(args []string) error {
	flags := flag.NewFlagSet("rules", flag.ContinueOnError)
	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}

	year := todayWarsaw().Year()

	switch {
	case flags.NArg() == 1:
		var ok bool
		if year, ok = parseYear(flags.Args()); !ok {
			return usageErr("rules", "rules takes a year like 2026, got %q", flags.Arg(0))
		}
	case flags.NArg() > 1:
		return usageErr("rules", "rules takes at most one YEAR, like 2026, got %q", flags.Args())
	}

	w := newReport(os.Stdout)
	printRules(w, year)
	return w.flush()
}

// printRules writes the rule figures of year, the monthly contributions and the warnings for missing ones.
func printRules(w *report, year int) {
	w.printf("Rules for %d, in PLN\n", year)

	unknowns, hasForecast := printRuleFigures(w, year)

	w.println("\nMonthly contributions")
	printContributions(w, year)

	printRuleNotes(w, year, unknowns, hasForecast)
}

// printRuleFigures writes one line per rule figure of year. It returns the labels of the
// figures that are missing, and whether any figure is a forecast.
func printRuleFigures(w *report, year int) (unknowns []string, hasForecast bool) {
	for _, k := range rules.Keys {
		v, st := rules.Lookup(year, k.Key)
		val := "n/a"
		if st != money.Unknown {
			val = money.Text(money.Amount{Grosze: money.RoundGrosze(v), Status: st})
		}

		hasForecast = hasForecast || st == money.Forecast
		if st == money.Unknown {
			unknowns = append(unknowns, k.Label)
		}

		line := fmt.Sprintf("  %-36s %10s  %-8s  %s", k.Label, val, st, rules.Source(year, k.Key))
		w.println(strings.TrimRight(line, " "))
	}

	return unknowns, hasForecast
}

// printContributions writes the monthly health and social contributions of year.
func printContributions(w *report, year int) {
	row := func(label string, a money.Amount, note string) {
		w.println(strings.TrimRight(fmt.Sprintf("  %-36s %10s  %s", label, money.Text(a), note), " "))
	}

	limit := func(i int) string {
		return money.ShortText(money.Amount{Grosze: rules.HealthThresholds[i], Status: money.Official})
	}

	row("health, yearly revenue up to "+limit(0), rules.HealthMonthly(year, 0), "")
	row("health, up to "+limit(1), rules.HealthMonthly(year, 1), "")
	row("health, above "+limit(1), rules.HealthMonthly(year, 2), "")

	pref, _ := rules.SocialMonthly(year, rules.PhasePreferential, rules.WithChorobowa)
	prefNo, _ := rules.SocialMonthly(year, rules.PhasePreferential, rules.WithoutChorobowa)
	without := func(a money.Amount) string {
		if a.Status == money.Unknown {
			return ""
		}
		return money.Text(a) + " without chorobowa"
	}

	row("social, preferential", pref, without(prefNo))
	full, fpfs := rules.SocialMonthly(year, rules.PhaseFull, rules.WithChorobowa)
	fullNo, _ := rules.SocialMonthly(year, rules.PhaseFull, rules.WithoutChorobowa)
	row("social, full", full, without(fullNo))
	row("FP/FS, full phase only", fpfs, "")
}

// printRuleNotes warns of each missing figure, and says what a forecast amount is.
func printRuleNotes(w *report, year int, unknowns []string, hasForecast bool) {
	for _, u := range unknowns {
		w.printf("%s no %d figure for %s; what depends on it shows n/a\n", tag(w, yellow, "WARN"), year, u)
	}

	if hasForecast {
		w.printf("%s ~ marks an amount based on a forecast, not the official figure\n", tag(w, cyan, "INFO"))
	}
}
