package config

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

const validConfig = `archive=/srv/invoices
[tax]   # podatek
nip=5260250274
form=ryczalt
payment=monthly
vat_status=exempt
rate=12
business_start=2025-06
revenue_basis=period_end   # confirmed
[zus]
ulga_until=2025-12
preferential_until=2027-12
chorobowa=yes
[client]
payment_days=7
calendar=PL
`

func TestParse(t *testing.T) {
	c, err := Parse(strings.NewReader(validConfig))
	if err != nil {
		t.Fatal(err)
	}

	want := Config{
		Archive:           "/srv/invoices",
		NIP:               "5260250274",
		BusinessStart:     time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC),
		Rate:              "12",
		RevenueBasis:      "period_end",
		UlgaUntil:         time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC),
		PreferentialUntil: time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC),
		Chorobowa:         true,
		PaymentDays:       7,
		ClientCalendar:    "PL",
	}

	if c != want {
		t.Errorf("got %+v\nwant %+v", c, want)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name, old, new, want string
		unsupported          bool
	}{
		{"unknown key", "chorobowa=yes", "chorobowa=yes\nchorobwa=no", "line 14: unknown key zus.chorobwa", false},
		{"key in wrong section", "chorobowa=yes", "chorobowa=yes\narchive=/srv", "unknown key zus.archive", false},
		{"unknown section", "[zus]", "[vat]", "unknown section [vat]", false},
		{"set twice", "payment=monthly", "payment=monthly\npayment=monthly", "tax.payment is set twice", false},
		{"not key=value", "[zus]", "[zus]\nulga", "not a key=value line", false},
		{"missing", "revenue_basis=period_end   # confirmed", "revenue_basis=", "tax.revenue_basis: required", false},
		{"bad choice", "chorobowa=yes", "chorobowa=tak", `zus.chorobowa: "tak" is not one of yes | no`, false},
		{"bad month", "business_start=2025-06", "business_start=06-2025", "is not a month like 2026-01", false},
		{"phases out of order", "preferential_until=2027-12", "preferential_until=2025-11", "must come after zus.ulga_until", false},
		{"phase before start", "ulga_until=2025-12", "ulga_until=2025-01", "zus.ulga_until: before tax.business_start", false},
		{"relative archive", "archive=/srv/invoices", "archive=invoices", `archive: "invoices" must be an absolute path`, false},
		{"bad NIP", "nip=5260250274", "nip=526-025-02-74", "tax.nip: \"526-025-02-74\" is not a valid NIP", false},
		{"NIP the schema refuses", "nip=5260250274", "nip=0000000000", "is not a valid NIP", false},
		{"quote never closed", "archive=/srv/invoices", `archive="/srv/invoices`, "line 1: archive: the value opens a quote and never closes it", false},
		{"bad NIP check digit", "nip=5260250274", "nip=5260250275", "is not a valid NIP", false},
		{"rate not in the act", "rate=12", "rate=13", `tax.rate: "13" is not one of 17 | 15`, false},
		{"client calendar", "calendar=PL", "calendar=DE", `client.calendar: "DE" is not PL or DE-<state>`, false},
		{"payment days", "payment_days=7", "payment_days=week", `client.payment_days: "week" is not a number`, false},
		{"other tax form", "form=ryczalt", "form=liniowy", "tax.form=liniowy, only ryczalt is supported", true},
		{"active VAT", "vat_status=exempt", "vat_status=active", "only exempt is supported", true},
		{"text after a quote", "archive=/srv/invoices", `archive="/srv/invoices" old`, "line 1: archive: text follows the closing quote", false},
		{"empty key", "[zus]", "[zus]\n=yes", "line 11: a line starts with = and names no key", false},
		{"r2 without bucket", "calendar=PL", "calendar=PL\n[r2]\nprofile=r2", "r2.bucket: required when [r2] has a profile", false},
		{"tax office", "calendar=PL", "calendar=PL\n[jpk]\ntax_office=14", `jpk.tax_office: "14" is not a 4-digit`, false},
		{"birth date", "calendar=PL", "calendar=PL\n[jpk]\nbirth_date=17.05.1990", `jpk.birth_date: "17.05.1990" is not a date`, false},
	}

	for _, c := range cases {
		in := strings.Replace(validConfig, c.old, c.new, 1)
		if in == validConfig {
			t.Fatalf("%s: %q not found in validConfig", c.name, c.old)
		}

		_, err := Parse(strings.NewReader(in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
		if errors.Is(err, ErrUnsupported) != c.unsupported {
			t.Errorf("%s: errors.Is(err, ErrUnsupported) = %v", c.name, !c.unsupported)
		}
	}
}

// A config with an unsupported setup and a real error exits 2, not 3: the
// error must not pass for an unsupported setup.
func TestParseUnsupportedWithOtherErrors(t *testing.T) {
	in := strings.Replace(validConfig, "form=ryczalt", "form=liniowy", 1)
	in = strings.Replace(in, "nip=5260250274", "nip=1", 1)

	_, err := Parse(strings.NewReader(in))
	if err == nil || errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "only ryczalt is supported") {
		t.Errorf("got %v", err)
	}
}

// Every rate and calendar Parse accepts is one the rules and calendar
// packages take without a panic.
func TestParseAcceptsWhatTheRulesTake(t *testing.T) {
	for _, rate := range rules.RyczaltRates {
		c, err := Parse(strings.NewReader(strings.Replace(validConfig, "rate=12", "rate="+rate, 1)))
		if err != nil {
			t.Fatalf("rate %s: %v", rate, err)
		}

		rules.RateBasisPoints(c.Rate)
	}

	cases := []string{"PL", "DE-BY +08-15", "DE-BY\t+08-15", "PL +12-31 +01-02"}

	for _, cal := range cases {
		c, err := Parse(strings.NewReader(strings.Replace(validConfig, "calendar=PL", "calendar="+cal, 1)))
		if err != nil {
			t.Fatalf("calendar %q: %v", cal, err)
		}

		calendar.IsWorkingDay(c.ClientCalendar, day(t, "2026-08-15"))
	}
}

func TestParseByteOrderMark(t *testing.T) {
	if _, err := Parse(strings.NewReader("\ufeff" + validConfig)); err != nil {
		t.Error(err)
	}
}

func TestParseCRLF(t *testing.T) {
	if _, err := Parse(strings.NewReader(strings.ReplaceAll(validConfig, "\n", "\r\n"))); err != nil {
		t.Error(err)
	}
}

func TestJPKMissing(t *testing.T) {
	got := JPK{FirstName: "Jan", TaxOffice: "1471"}.Missing()
	if want := []string{"birth_date", "surname"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseValue(t *testing.T) {
	cases := map[string]string{
		` plain # comment`:  "plain",
		` "a #1" # comment`: "a #1",
		` x "a #1" y`:       `x "a #1" y`,
		` # only a comment`: "",
		`'single # quoted'`: "single # quoted",
		`it's # comment`:    "it's",
		`no#space`:          "no#space",
		`"quoted"`:          "quoted",
		`"quoted"	# tab`:    "quoted",
	}

	for in, want := range cases {
		if got, err := parseValue(in); err != nil || got != want {
			t.Errorf("parseValue(%q) = %q, %v, want %q", in, got, err, want)
		}
	}

	bad := map[string]error{
		`"never closed # here`: errUnclosedQuote,
		`"a" b`:                errAfterQuote,
		`"a"#b`:                errAfterQuote,
		`'a' # c 'd`:           nil,
	}

	for in, want := range bad {
		if got, err := parseValue(in); err != want {
			t.Errorf("parseValue(%q) = %q, %v, want error %v", in, got, err, want)
		}
	}
}

// The error names the line and the key, and never the value: it may be a
// secret pasted on the wrong line.
func TestParseUnclosedQuoteHidesValue(t *testing.T) {
	in := strings.Replace(validConfig, "payment=monthly", `payment="s3cret`, 1)

	_, err := Parse(strings.NewReader(in))
	if err == nil || !strings.Contains(err.Error(), "line 5: tax.payment:") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("got %v", err)
	}
}

func TestValidNIPSchemaPattern(t *testing.T) {
	cases := map[string]bool{
		"5260250274": true, "0000000000": false, "1000000000": false,
		"526025027": false, "52602502740": false,
	}

	for nip, want := range cases {
		if got := ValidNIP(nip); got != want {
			t.Errorf("ValidNIP(%q) = %v, want %v", nip, got, want)
		}
	}
}

func TestParseSuspension(t *testing.T) {
	cases := []struct{ conf, want string }{
		{"suspended_until=2027-06", "tax.suspended_until: needs tax.suspended_from"},
		{"suspended_from=2027-06\nsuspended_until=2027-01", "tax.suspended_until: before tax.suspended_from"},
		{"suspended_from=2025-01", "tax.suspended_from: before tax.business_start"},
	}

	for _, c := range cases {
		in := strings.Replace(validConfig, "business_start=2025-06", "business_start=2025-06\n"+c.conf, 1)
		if _, err := Parse(strings.NewReader(in)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v", c.conf, err)
		}
	}

	in := strings.Replace(validConfig, "business_start=2025-06", "business_start=2025-06\nsuspended_from=2027-01", 1)
	c, err := Parse(strings.NewReader(in))
	if err != nil || !c.Suspended(day(t, "2030-05-01")) || c.Suspended(day(t, "2026-12-01")) {
		t.Errorf("open-ended suspension: %v %+v", err, c.SuspendedFrom)
	}
}

// day parses a YYYY-MM-DD date.
func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}

	return d
}

func TestExpandHome(t *testing.T) {
	t.Setenv("HOME", "/home/jan")

	cases := map[string]string{
		"~":          "/home/jan",
		"~/invoices": "/home/jan/invoices",
		"/srv/x":     "/srv/x",
		"~jan/x":     "~jan/x",
		"":           "",
	}

	for in, want := range cases {
		if got, err := ExpandHome(in); err != nil || got != want {
			t.Errorf("ExpandHome(%q) = %q, %v, want %q", in, got, err, want)
		}
	}

	// no home directory: a path with ~ is an error, any other path is not
	t.Setenv("HOME", "")
	if got, err := ExpandHome("~/invoices"); err == nil || got != "~/invoices" {
		t.Errorf("no home: %q, %v", got, err)
	}

	if got, err := ExpandHome("/srv/x"); err != nil || got != "/srv/x" {
		t.Errorf("no home, absolute path: %q, %v", got, err)
	}
}

func TestParseNoHomeDirectory(t *testing.T) {
	t.Setenv("HOME", "")

	in := strings.Replace(validConfig, "archive=/srv/invoices", "archive=~/invoices", 1)
	_, err := Parse(strings.NewReader(in))
	if err == nil || !strings.Contains(err.Error(), "the home directory is unknown") ||
		strings.Contains(err.Error(), "must be an absolute path") {
		t.Errorf("archive: %v", err)
	}
}
