// Package config reads ryczalt.conf into a Config. It does not find or open the
// file, and it returns errors, not exit codes. The only environment lookup is
// the home directory, used to expand ~.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// Config holds the checked values of ryczalt.conf. Rate and ClientCalendar are
// valid for rules.RateBasisPoints and the calendar functions, which panic on
// anything else.
type Config struct {
	Archive           string    // folder holding the YYYY-MM invoice folders
	NIP               string    // the seller's NIP; invoices from anyone else are not revenue
	BusinessStart     time.Time // first month of business
	SuspendedFrom     time.Time // first month the business is suspended (zawieszenie); zero = never
	SuspendedUntil    time.Time // last suspended month; zero = until further notice
	Rate              string    // ryczałt rate in percent, e.g. "12"
	RevenueBasis      string    // period_end | service, see ryczalt.conf.example
	UlgaUntil         time.Time // last month of ulga na start; zero = never had it
	PreferentialUntil time.Time // last month of preferential ZUS; zero = never had it
	Chorobowa         bool      // voluntary sickness insurance
	PaymentDays       int       // days the client has to pay
	ClientCalendar    string    // whose holidays move the client's deadline, see calendar.Valid

	Ksef Ksef // how to run ksef-cli
	R2   R2   // the off-site copy
	JPK  JPK  // what JPK_EWP asks for
}

// Ksef is the [ksef] section: how to run ksef-cli.
type Ksef struct {
	Bin    string // ksef-cli binary; "" = ksef from PATH
	Config string // KSEF_CONFIG for it; "" = ksef-cli's own default
}

// R2 is the [r2] section: the off-site copy.
type R2 struct {
	Bucket   string // "" = none
	Profile  string // the aws profile
	Endpoint string // the endpoint URL
}

// JPK is the [jpk] section: what JPK_EWP asks for about the taxpayer.
type JPK struct {
	FirstName string // the taxpayer's first name
	Surname   string // the taxpayer's surname
	BirthDate string // YYYY-MM-DD
	TaxOffice string // kod urzędu skarbowego, 4 digits
	Email     string // the taxpayer's email address
}

// Missing names the [jpk] keys a JPK_EWP file needs and lacks.
func (j JPK) Missing() []string {
	var m []string
	for k, v := range map[string]string{
		"first_name": j.FirstName, "surname": j.Surname,
		"birth_date": j.BirthDate, "tax_office": j.TaxOffice,
	} {
		if v == "" {
			m = append(m, k)
		}
	}
	slices.Sort(m)

	return m
}

// configKeys lists every accepted key as section.key; archive has no section.
// A section is known when some key starts with its name and a dot.
var configKeys = []string{
	"archive",
	"tax.nip", "tax.form", "tax.payment", "tax.vat_status", "tax.business_start", "tax.suspended_from", "tax.suspended_until",
	"tax.rate", "tax.revenue_basis",
	"zus.ulga_until", "zus.preferential_until", "zus.chorobowa",
	"client.payment_days", "client.calendar",
	"ksef.bin", "ksef.config",
	"r2.bucket", "r2.profile", "r2.endpoint",
	"jpk.first_name", "jpk.surname", "jpk.birth_date", "jpk.tax_office", "jpk.email",
}

// ErrUnsupported marks a setup ryczalt does not handle; the commands exit 3 on
// it. Parse wraps it only when nothing else in the file is wrong.
var ErrUnsupported = errors.New("unsupported setup")

var (
	taxOfficeCode = regexp.MustCompile(`^\d{4}$`)

	errUnclosedQuote = errors.New("the value opens a quote and never closes it")
	errAfterQuote    = errors.New("text follows the closing quote; quote the whole value")
)

// Parse reads key=value lines with shell-style values under optional
// [section] headers. A malformed line stops it; problems with values are
// all reported together. The Config is meaningless when the error is not nil.
func Parse(r io.Reader) (Config, error) {
	vals, err := readSettings(r)
	if err != nil {
		return Config{}, err
	}

	return checkSettings(vals)
}

// readSettings reads the lines into values by their full key, section
// included. It checks the shape of the lines and the key names, not the values.
func readSettings(r io.Reader) (map[string]string, error) {
	vals := map[string]string{}
	section := ""
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if n == 1 {
			line = strings.TrimPrefix(line, "\ufeff") // byte order mark some editors add
		}

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if head, err := parseValue(line); err == nil && strings.HasPrefix(head, "[") && strings.HasSuffix(head, "]") {
			section = strings.TrimSpace(head[1 : len(head)-1])
			if !slices.ContainsFunc(
				configKeys,
				func(k string) bool { return strings.HasPrefix(k, section+".") },
			) {
				return nil, fmt.Errorf("line %d: unknown section [%s]", n, section)
			}

			continue
		}

		k, raw, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: not a key=value line: %q", n, line)
		}

		key := strings.TrimSpace(k)
		if key == "" {
			return nil, fmt.Errorf("line %d: a line starts with = and names no key", n)
		}

		if section != "" {
			key = section + "." + key
		}

		if !slices.Contains(configKeys, key) {
			return nil, fmt.Errorf("line %d: unknown key %s", n, key)
		}
		if _, dup := vals[key]; dup {
			return nil, fmt.Errorf("line %d: %s is set twice", n, key)
		}

		// the error names the key, never the value: it may be a secret on the wrong line
		val, err := parseValue(raw)
		if err != nil {
			return nil, fmt.Errorf("line %d: %s: %w", n, key, err)
		}

		vals[key] = val
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	return vals, nil
}

// checker turns the values into a config and collects what is wrong with them.
type checker struct {
	vals        map[string]string
	errs        []error
	unsupported int // how many of errs wrap ErrUnsupported
}

// checkSettings checks every value and builds the config; all problems come
// back together, in the order of the config file's sections.
func checkSettings(vals map[string]string) (Config, error) {
	k := &checker{vals: vals}

	var c Config
	k.archive(&c)
	k.tax(&c)
	k.zus(&c)
	k.client(&c)
	k.ksef(&c)
	k.r2(&c)
	k.jpk(&c)

	// exit 3 must not hide a real error, so with one the unsupported lines lose ErrUnsupported
	if k.unsupported < len(k.errs) {
		for i, err := range k.errs {
			if errors.Is(err, ErrUnsupported) {
				k.errs[i] = errors.New(err.Error())
			}
		}
	}

	return c, errors.Join(k.errs...)
}

// val is the value of key, "" when it is not set. key must be one of
// configKeys, so a misspelt key in this file panics in the tests instead of
// reading as unset.
func (k *checker) val(key string) string {
	if !slices.Contains(configKeys, key) {
		panic("config: no key " + key)
	}

	return k.vals[key]
}

func (k *checker) bad(key, msg string) { k.errs = append(k.errs, fmt.Errorf("%s: %s", key, msg)) }

// expand is ExpandHome for the value of key; a home directory that is unknown
// is an error of the key, and the path stays as written.
func (k *checker) expand(key, path string) string {
	p, err := ExpandHome(path)
	if err != nil {
		k.bad(key, fmt.Sprintf("%q starts with ~ but the home directory is unknown; write the full path", path))
	}

	return p
}

func (k *checker) required(key string) string {
	v := k.val(key)
	if v == "" {
		k.bad(key, "required")
	}
	return v
}

// only requires key to equal want. Any other value is valid but unsupported,
// so its error wraps ErrUnsupported.
func (k *checker) only(key, want string) {
	if v := k.required(key); v != "" && v != want {
		k.unsupported++
		k.errs = append(
			k.errs,
			fmt.Errorf("%w: %s=%s, only %s is supported", ErrUnsupported, key, v, want),
		)
	}
}

func (k *checker) oneOf(key string, allowed ...string) string {
	v := k.required(key)
	if v != "" && !slices.Contains(allowed, v) {
		k.bad(key, fmt.Sprintf("%q is not one of %s", v, strings.Join(allowed, " | ")))
	}
	return v
}

func (k *checker) month(key string) time.Time {
	v := k.val(key)
	if v == "" {
		return time.Time{}
	}

	t, err := time.Parse("2006-01", v)
	if err != nil {
		k.bad(key, fmt.Sprintf("%q is not a month like 2026-01", v))
	}

	return t
}

func (k *checker) archive(c *Config) {
	n := len(k.errs)
	c.Archive = k.expand("archive", k.required("archive"))

	if len(k.errs) == n && c.Archive != "" && !filepath.IsAbs(c.Archive) {
		k.bad("archive", fmt.Sprintf("%q must be an absolute path or start with ~/", c.Archive))
	}
}

// tax checks the [tax] section.
func (k *checker) tax(c *Config) {
	if c.NIP = k.required("tax.nip"); c.NIP != "" && !ValidNIP(c.NIP) {
		k.bad("tax.nip", fmt.Sprintf("%q is not a valid NIP (10 digits, no dashes)", c.NIP))
	}

	k.only("tax.form", "ryczalt")
	k.only("tax.payment", "monthly")
	k.only("tax.vat_status", "exempt")

	k.required("tax.business_start")
	c.BusinessStart = k.month("tax.business_start")

	c.SuspendedFrom, c.SuspendedUntil = k.month("tax.suspended_from"), k.month("tax.suspended_until")
	switch {
	case !c.SuspendedUntil.IsZero() && c.SuspendedFrom.IsZero():
		k.bad("tax.suspended_until", "needs tax.suspended_from")
	case !c.SuspendedUntil.IsZero() && c.SuspendedUntil.Before(c.SuspendedFrom):
		k.bad("tax.suspended_until", "before tax.suspended_from")
	case !c.SuspendedFrom.IsZero() && !c.BusinessStart.IsZero() && c.SuspendedFrom.Before(c.BusinessStart):
		k.bad("tax.suspended_from", "before tax.business_start")
	}

	c.Rate = k.oneOf("tax.rate", rules.RyczaltRates...)
	c.RevenueBasis = k.oneOf("tax.revenue_basis", "period_end", "service")
}

// zus checks the [zus] section.
func (k *checker) zus(c *Config) {
	c.UlgaUntil = k.month("zus.ulga_until")
	c.PreferentialUntil = k.month("zus.preferential_until")
	for _, p := range []struct {
		key string
		t   time.Time
	}{{"zus.ulga_until", c.UlgaUntil}, {"zus.preferential_until", c.PreferentialUntil}} {
		if !p.t.IsZero() && !c.BusinessStart.IsZero() && p.t.Before(c.BusinessStart) {
			k.bad(p.key, "before tax.business_start")
		}
	}

	if !c.UlgaUntil.IsZero() && !c.PreferentialUntil.IsZero() &&
		!c.PreferentialUntil.After(c.UlgaUntil) {
		k.bad("zus.preferential_until", "must come after zus.ulga_until")
	}

	c.Chorobowa = k.oneOf("zus.chorobowa", "yes", "no") == "yes"
}

// client checks the [client] section.
func (k *checker) client(c *Config) {
	if v := k.required("client.payment_days"); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 365 {
			k.bad("client.payment_days", fmt.Sprintf("%q is not a number of days", v))
		} else {
			c.PaymentDays = n
		}
	}

	if c.ClientCalendar = strings.Join(strings.Fields(k.required("client.calendar")), " "); c.ClientCalendar != "" &&
		!calendar.Valid(c.ClientCalendar) {
		k.bad(
			"client.calendar",
			fmt.Sprintf(
				"%q is not PL or DE-<state> (e.g. DE-BY), with optional +MM-DD days",
				c.ClientCalendar,
			),
		)
	}
}

// ksef reads the [ksef] section.
func (k *checker) ksef(c *Config) {
	c.Ksef = Ksef{
		Bin:    k.expand("ksef.bin", k.val("ksef.bin")),
		Config: k.expand("ksef.config", k.val("ksef.config")),
	}
}

// jpk checks the [jpk] section.
func (k *checker) jpk(c *Config) {
	c.JPK = JPK{
		FirstName: k.val("jpk.first_name"),
		Surname:   k.val("jpk.surname"),
		Email:     k.val("jpk.email"),
	}

	if c.JPK.BirthDate = k.val("jpk.birth_date"); c.JPK.BirthDate != "" {
		if _, err := time.Parse(time.DateOnly, c.JPK.BirthDate); err != nil {
			k.bad("jpk.birth_date", fmt.Sprintf("%q is not a date like 1990-05-17", c.JPK.BirthDate))
		}
	}

	if c.JPK.TaxOffice = k.val("jpk.tax_office"); c.JPK.TaxOffice != "" && !taxOfficeCode.MatchString(c.JPK.TaxOffice) {
		k.bad(
			"jpk.tax_office",
			fmt.Sprintf(
				"%q is not a 4-digit tax office code (kod urzedu skarbowego)",
				c.JPK.TaxOffice,
			),
		)
	}
}

// r2 checks the [r2] section.
func (k *checker) r2(c *Config) {
	c.R2 = R2{Bucket: k.val("r2.bucket"), Profile: k.val("r2.profile"), Endpoint: k.val("r2.endpoint")}

	if c.R2.Bucket == "" && (c.R2.Profile != "" || c.R2.Endpoint != "") {
		k.bad("r2.bucket", "required when [r2] has a profile or an endpoint")
	}
}

// parseValue reads a value the way the shell would: a " #" outside quotes
// starts a comment. A value that opens with a quote must close it, and only a
// comment may follow.
func parseValue(s string) (string, error) {
	if q := strings.TrimLeft(s, " \t"); len(q) != len(s) && strings.HasPrefix(q, "#") {
		return "", nil
	}

	s = strings.TrimSpace(s)
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		end := strings.IndexByte(s[1:], s[0])
		if end < 0 {
			return "", errUnclosedQuote
		}

		rest := s[2+end:]
		if rest != "" && (strings.TrimLeft(rest, " \t") == rest || !strings.HasPrefix(strings.TrimSpace(rest), "#")) {
			return "", errAfterQuote
		}

		return s[1 : 1+end], nil
	}

	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case (c == '"' || c == '\'') && strings.IndexByte(s[i+1:], c) >= 0:
			quote = c
		case c == '#' && i > 0 && (s[i-1] == ' ' || s[i-1] == '\t'):
			return strings.TrimSpace(s[:i]), nil
		}
	}

	return strings.TrimSpace(s), nil
}

// ExpandHome turns a leading ~ into the home directory; any other path stays
// as it is. With no home directory, a path that starts with ~ comes back
// unchanged, with an error.
func ExpandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return path, fmt.Errorf("the home directory is unknown: %w", err)
	}

	return filepath.Join(home, path[1:]), nil
}

// nipSchema is the pattern the FA(3) schema holds a NIP to: no 0 first, no 00
// after it. It is the one ksef-cli applies.
var nipSchema = regexp.MustCompile(`^[1-9]((\d[1-9])|([1-9]\d))\d{7}$`)

// ValidNIP checks the 10 digits, the schema pattern and the check digit of a
// Polish tax id. It is copied from ksef-cli, internal/fa3/validate.go.
func ValidNIP(nip string) bool {
	if !nipSchema.MatchString(nip) {
		return false
	}

	sum := 0
	for i := range 10 {
		if nip[i] < '0' || nip[i] > '9' {
			return false
		}
		if i < 9 {
			sum += []int{6, 5, 7, 2, 3, 4, 5, 6, 7}[i] * int(nip[i]-'0')
		}
	}

	return sum%11 == int(nip[9]-'0')
}

// Suspended reports whether month m (its first day) is a month of the
// business suspended in full: no ZUS, no health contribution, no invoice.
// NOTE: whole months only
func (c Config) Suspended(m time.Time) bool {
	return !c.SuspendedFrom.IsZero() && !m.Before(c.SuspendedFrom) &&
		(c.SuspendedUntil.IsZero() || !m.After(c.SuspendedUntil))
}
