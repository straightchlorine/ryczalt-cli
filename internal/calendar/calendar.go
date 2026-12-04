// Package calendar handles Polish and German public holidays, working days,
// the shifting of a deadline to the next working day and the Warsaw time zone.
// No function reads the time; time is measured once and passed down.
package calendar

import (
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // embeds the time zone database, so Warsaw loads on any OS
)

// deStates are the German lands, as ISO 3166-2 codes without "DE-".
var deStates = []string{
	"BB", "BE", "BW", "BY", "HB", "HE", "HH", "MV",
	"NI", "NW", "RP", "SH", "SL", "SN", "ST", "TH",
}

// Valid reports whether cal names a holiday calendar: "PL", or
// "DE-" plus a state, e.g. "DE-BY", optionally followed by fixed days a
// town keeps on top, e.g. "DE-BY +08-08" for Augsburg's Friedensfest.
func Valid(cal string) bool {
	f := strings.Fields(cal)
	if len(f) == 0 {
		return false
	}

	state, ok := strings.CutPrefix(f[0], "DE-")
	if f[0] != "PL" && (!ok || !slices.Contains(deStates, state)) {
		return false
	}

	for _, extra := range f[1:] {
		if _, err := time.Parse("+01-02", extra); err != nil {
			return false
		}
	}

	return true
}

// easter returns Easter Sunday of the Gregorian calendar, as midnight UTC, by
// the anonymous Gregorian algorithm (Meeus/Jones/Butcher).
func easter(y int) time.Time {
	a := y % 19
	b, c := y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3

	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	n := h + l - 7*m + 114

	return time.Date(y, time.Month(n/31), n%31+1, 0, 0, 0, 0, time.UTC)
}

// isHoliday reports a public holiday in calendar cal. cal comes from a
// checked config (Valid), so anything else is a bug, not a typo
// to turn into "no holidays".
func isHoliday(cal string, t time.Time) bool {
	if !Valid(cal) {
		panic(fmt.Sprintf("isHoliday: unknown calendar %q", cal))
	}

	f := strings.Fields(cal)
	if slices.Contains(f[1:], t.Format("+01-02")) {
		return true
	}
	if f[0] == "PL" {
		return isHolidayPL(t)
	}

	return isHolidayDE(strings.TrimPrefix(f[0], "DE-"), t)
}

// isHolidayPL reports a public holiday in Poland (ustawa o dniach wolnych od pracy).
func isHolidayPL(t time.Time) bool {
	y, m, d := t.Date()
	switch e := t.YearDay() - easter(y).YearDay(); {
	case m == time.December && d == 24: // Wigilia Bożego Narodzenia, a holiday from 2025
		return y >= 2025
	case m == time.January && d == 1, // Nowy Rok
		m == time.January && d == 6,   // Święto Trzech Króli
		e == 0,                        // Wielkanoc
		e == 1,                        // Poniedziałek Wielkanocny
		m == time.May && d == 1,       // Święto Pracy
		m == time.May && d == 3,       // Święto Konstytucji 3 Maja
		e == 49,                       // Zielone Świątki
		e == 60,                       // Boże Ciało
		m == time.August && d == 15,   // Wniebowzięcie Najświętszej Maryi Panny
		m == time.November && d == 1,  // Wszystkich Świętych
		m == time.November && d == 11, // Narodowe Święto Niepodległości
		m == time.December && d == 25, // pierwszy dzień Bożego Narodzenia
		m == time.December && d == 26: // drugi dzień Bożego Narodzenia
		return true
	}

	return false
}

// isHolidayDE covers the holidays a whole state keeps. Holidays only some
// municipalities keep are left to +MM-DD in the calendar, such as Mariä
// Himmelfahrt in Catholic Bavaria (DE-BY +08-15) or Fronleichnam in parts of
// Saxony and Thuringia.
func isHolidayDE(state string, t time.Time) bool {
	y, m, d := t.Date()
	in := func(states string) bool { return slices.Contains(strings.Fields(states), state) }
	switch e := t.YearDay() - easter(y).YearDay(); {
	case m == time.January && d == 1, // Neujahr
		e == -2,                       // Karfreitag
		e == 1,                        // Ostermontag
		m == time.May && d == 1,       // Tag der Arbeit
		e == 39,                       // Christi Himmelfahrt
		e == 50,                       // Pfingstmontag
		m == time.October && d == 3,   // Tag der Deutschen Einheit
		m == time.December && d == 25, // 1. Weihnachtstag
		m == time.December && d == 26: // 2. Weihnachtstag
		return true
	case e == 0, e == 49: // Ostersonntag, Pfingstsonntag
		return in("BB")
	case e == 60: // Fronleichnam
		return in("BW BY HE NW RP SL")
	case m == time.January && d == 6: // Heilige Drei Könige
		return in("BW BY ST")
	case m == time.March && d == 8: // Internationaler Frauentag
		return in("BE") && y >= 2019 || in("MV") && y >= 2023
	case m == time.August && d == 15: // Mariä Himmelfahrt
		return in("SL")
	case m == time.September && d == 20: // Weltkindertag
		return in("TH") && y >= 2019
	case m == time.October && d == 31: // Reformationstag
		return in("BB MV SN ST TH") || in("HB HH NI SH") && y >= 2018
	case m == time.November && d == 1: // Allerheiligen
		return in("BW BY NW RP SL")
	case m == time.November && d >= 16 && d <= 22 && t.Weekday() == time.Wednesday: // Buß- und Bettag
		return in("SN")
	}

	return false
}

// IsWorkingDay reports whether t is neither a weekend day nor a holiday of cal.
// cal must pass Valid; anything else panics.
func IsWorkingDay(cal string, t time.Time) bool {
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday && !isHoliday(cal, t)
}

// ShiftDeadline moves a deadline that falls on a Saturday, a Sunday or a
// holiday to the next working day.
// Polish tax law (Ordynacja podatkowa art. 12 § 5), Polish civil law (KC art. 115)
// and German civil law (BGB § 193) all do the same. cal must pass Valid.
func ShiftDeadline(cal string, t time.Time) time.Time {
	for !IsWorkingDay(cal, t) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// NextMonthDeadline is the given day of the month after the one t falls in, moved to the
// next working day of cal. December rolls into January of the next year. day must be
// 1-28, as a later day overflows into the month after (31 February is 3 March); cal
// must pass Valid.
func NextMonthDeadline(cal string, t time.Time, day int) time.Time {
	return ShiftDeadline(cal, time.Date(t.Year(), t.Month()+1, day, 0, 0, 0, 0, time.UTC))
}

// Warsaw is the Europe/Warsaw time zone, which fixes the calendar day of an instant.
var Warsaw = func() *time.Location {
	l, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		panic(err)
	}
	return l
}()

// WarsawDay is the calendar day in Poland at the instant t, as UTC midnight.
func WarsawDay(t time.Time) time.Time {
	y, m, d := t.In(Warsaw).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
