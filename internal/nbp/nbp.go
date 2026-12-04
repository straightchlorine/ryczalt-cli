// Package nbp asks the National Bank of Poland for the table A mid rate of a
// currency and keeps the answers in a cache directory. It knows no invoices
// and never reads the clock or the environment: the caller passes the address,
// the directory, the user agent and the time.
package nbp

import (
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
)

// Rate is a mid rate from an NBP table A.
type Rate struct {
	Mid   string // PLN per unit, e.g. "4.2322"
	Table string // e.g. "212/A/NBP/2026"
	Date  string // publication day, as 2026-10-30
}

// DefaultURL is NBP's table A endpoint. A lookup appends /CURRENCY/FROM/TO/.
const DefaultURL = "https://api.nbp.pl/api/exchangerates/rates/a"

// lookback is how many days before the revenue date a lookup asks for, so that
// a run of holidays still ends on a table.
const lookback = 10

// currencyPattern is what a currency code must look like before it goes into
// a URL and a file name.
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Client asks NBP for table A rates and keeps the answers on disk.
type Client struct {
	BaseURL   string           // the table A endpoint, DefaultURL unless a test says otherwise
	Dir       string           // the cache directory; the answers go into its nbp folder
	UserAgent string           // sent with every request
	Now       func() time.Time // tells whether a table is out yet
}

// Rate is the rate for converting revenue in a foreign currency: the
// NBP table A published on the last business day before the revenue date
// (art. 11a ust. 1 ustawy o PIT). The answer is cached in Dir.
// It fails while that table is not out yet, which is before noon Warsaw time
// on its day. revenue must be a date at UTC midnight, and Now must be set.
func (c Client) Rate(currency string, revenue time.Time) (Rate, error) {
	if !currencyPattern.MatchString(currency) {
		return Rate{}, fmt.Errorf("currency %q is not a three-letter code", currency)
	}

	before, table := rateDays(revenue)
	now := c.Now().In(calendar.Warsaw)
	today := calendar.WarsawDay(now)
	if table.After(today) || table.Equal(today) && now.Hour() < 12 {
		return Rate{}, notPublished(currency, revenue, table)
	}

	path := c.cachePath(currency, before)
	if r, ok := readRateCache(path, before); ok {
		return r, nil
	}

	r, err := c.fetch(currency, revenue, before)
	if err != nil {
		return Rate{}, err
	}

	// An older table than the applicable one, while that one is under four days
	// old, means NBP has not published it yet, so it is not cached. Once the
	// day is further back, the older table is right because NBP skipped that day.
	if published, _ := time.Parse(time.DateOnly, r.Date); published.Before(table) && today.Sub(table) < 4*24*time.Hour {
		return Rate{}, notPublished(currency, revenue, table)
	}

	writeRateCache(path, r)

	return r, nil
}

// rateDays are the day before the revenue date, which ends the range asked
// for, and the day of the table that applies.
func rateDays(revenue time.Time) (before, table time.Time) {
	before = revenue.AddDate(0, 0, -1)

	// the table that applies is the one of the last working day up to
	// before; NBP publishes it around noon that day
	table = before
	for !calendar.IsWorkingDay("PL", table) {
		table = table.AddDate(0, 0, -1)
	}

	return before, table
}

// notPublished is the error for a table that is not out yet.
func notPublished(currency string, revenue, table time.Time) error {
	return fmt.Errorf("the %s rate for revenue on %s comes from NBP's table of %s %s, "+
		"published that day around noon; try again then", currency, revenue.Format(time.DateOnly),
		table.Weekday().String()[:3], table.Format(time.DateOnly))
}

// cachePath is the file that holds the answer for a currency and the day
// that ends the range.
func (c Client) cachePath(currency string, before time.Time) string {
	return filepath.Join(
		c.Dir,
		"nbp",
		strings.ToLower(currency)+"-"+before.Format(time.DateOnly)+".json",
	)
}

// readRateCache reads a cached answer. A file that is missing, unreadable,
// damaged or too new for the day is a miss, so it is fetched again and overwritten.
func readRateCache(path string, before time.Time) (r Rate, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &r) != nil || !r.valid(before) {
		return Rate{}, false
	}

	return r, true
}

// writeRateCache keeps an answer for the next lookup.
func writeRateCache(path string, r Rate) {
	b, _ := json.Marshal(r)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
		_ = os.WriteFile(path, b, 0o600) // a failed write only costs a lookup next time
	}
}

// fetch asks NBP for the last table up to before.
func (c Client) fetch(currency string, revenue, before time.Time) (Rate, error) {
	// a range, so a weekend or holiday resolves to the table before it
	u := fmt.Sprintf("%s/%s/%s/%s/?format=json", c.BaseURL, strings.ToLower(currency),
		before.AddDate(0, 0, -lookback).Format(time.DateOnly), before.Format(time.DateOnly))

	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return Rate{}, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return Rate{}, fmt.Errorf("NBP rate lookup: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // read only; nothing to lose

	noRate := fmt.Errorf("NBP has no %s rate in the %d days before %s",
		currency, lookback, revenue.Format(time.DateOnly))

	// NBP answers 404 for a range with no table in it
	if resp.StatusCode == http.StatusNotFound {
		return Rate{}, noRate
	}
	if resp.StatusCode != http.StatusOK {
		return Rate{}, fmt.Errorf("NBP rate lookup: %s for %s", resp.Status, u)
	}

	var body struct {
		Rates []struct {
			No, EffectiveDate string
			Mid               json.Number
		}
	}

	// a real reply is a few kilobytes; the cap stops a runaway one
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Rate{}, fmt.Errorf("NBP rate lookup: %w", err)
	}

	if len(body.Rates) == 0 {
		return Rate{}, noRate
	}

	last := body.Rates[len(body.Rates)-1]
	r := Rate{Mid: last.Mid.String(), Table: last.No, Date: last.EffectiveDate}
	if !r.valid(before) {
		return Rate{}, fmt.Errorf("NBP sent an unusable rate: %+v", r)
	}

	return r, nil
}

// valid reports whether r has a positive mid rate, a table number and a
// publication date on or before day.
func (r Rate) valid(day time.Time) bool {
	mid, ok := new(big.Rat).SetString(r.Mid)
	published, err := time.Parse(time.DateOnly, r.Date)
	return ok && mid.Sign() > 0 && r.Table != "" && err == nil && !published.After(day)
}
