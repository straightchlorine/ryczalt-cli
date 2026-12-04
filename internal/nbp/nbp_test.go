package nbp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/calendar"
)

func TestRateRejectsBadCache(t *testing.T) {
	var calls []string
	nbp := testNBP(fakeNBP(t, threeTables, &calls), t.TempDir(), afterwards)

	revenue := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	path := filepath.Join(nbp.Dir, "nbp", "eur-2026-10-30.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	// damaged, zero and too-late cache entries are fetched again, not used
	cases := []string{
		`{"Mid":"abc","Table":"x","Date":"2026-10-30"}`,
		`{"Mid":"0","Table":"x","Date":"2026-10-30"}`,
		`{"Mid":"4.1","Table":"x","Date":"2026-10-31"}`,
		`{"Mid":"4,39"`,
	}

	for _, bad := range cases {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}

		r, err := nbp.Rate("EUR", revenue)
		if err != nil || r.Mid != "4.3955" {
			t.Errorf("cache %s: got %+v, %v", bad, r, err)
		}
	}

	if len(calls) != 4 {
		t.Errorf("want a fetch per damaged entry, got %d", len(calls))
	}

	if _, err := nbp.Rate("../x", revenue); err == nil {
		t.Error("want an error for a currency that is not a code")
	}
}

// Two lookups of one rate ask NBP once: the first keeps its answer in the
// cache directory and the second reads it from there.
func TestRateCached(t *testing.T) {
	var calls []string
	nbp := testNBP(fakeNBP(t, threeTables, &calls), t.TempDir(), afterwards)
	revenue := day(t, "2026-10-31")

	// the day before the revenue date, 30 October, ends the range of ten days
	for range 2 {
		r, err := nbp.Rate("EUR", revenue)
		if err != nil || r.Mid != "4.3955" || r.Table != "212/A/NBP/2026" || r.Date != "2026-10-30" {
			t.Fatalf("got %+v, %v", r, err)
		}

		if _, err := os.Stat(filepath.Join(nbp.Dir, "nbp", "eur-2026-10-30.json")); err != nil {
			t.Errorf("no cache file after the lookup: %v", err)
		}

		if len(calls) != 1 || calls[0] != "/eur/2026-10-20/2026-10-30/" {
			t.Errorf("NBP calls: %q", calls)
		}
	}
}

// Revenue on Thursday 12 November 2026 follows Wednesday 11 November, a
// public holiday with no table, so the table that applies is Tuesday 10
// November's. That table is already out on the revenue date.
func TestRateDayBeforeIsHoliday(t *testing.T) {
	body := `{"rates":[{"no":"218/A/NBP/2026","effectiveDate":"2026-11-10","mid":4.2}]}`
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, calendar.Warsaw)
	nbp := testNBP(fakeNBP(t, &body, nil), t.TempDir(), &now)

	before, table := rateDays(day(t, "2026-11-12"))
	if got := before.Format(time.DateOnly) + " " + table.Format(time.DateOnly); got != "2026-11-11 2026-11-10" {
		t.Errorf("range ends and table day: %s", got)
	}

	// the table of the 10th is the right one, not an older one still awaited
	r, err := nbp.Rate("EUR", day(t, "2026-11-12"))
	if err != nil || r.Date != "2026-11-10" {
		t.Errorf("got %+v, %v", r, err)
	}
}

// Revenue on Monday 5 October 2026 takes Friday 2 October's table, which
// NBP publishes around noon that Friday.
func TestRatePublication(t *testing.T) {
	var body string
	url := fakeNBP(t, &body, nil)
	answer := func(published string) {
		body = `{"rates":[{"no":"190/A/NBP/2026","effectiveDate":"` + published + `","mid":4.27}]}`
	}

	var now time.Time
	at := func(s string) { now = warsawTime(t, s) }
	revenue := day(t, "2026-10-05")

	answer("2026-10-02")
	at("2026-10-02 10:00")
	if _, err := testNBP(url, t.TempDir(), &now).Rate("EUR", revenue); err == nil || !strings.Contains(err.Error(), "table of Fri 2026-10-02") {
		t.Errorf("Friday morning: %v", err)
	}

	// after noon, but NBP still answers with Thursday's table: not cached
	cache := t.TempDir()
	at("2026-10-02 12:30")
	answer("2026-10-01")
	if _, err := testNBP(url, cache, &now).Rate("EUR", revenue); err == nil {
		t.Error("an older table while Friday's is due must not be used")
	}

	answer("2026-10-02")
	at("2026-10-03 09:00") // Saturday: Friday's table is out
	if r, err := testNBP(url, cache, &now).Rate("EUR", revenue); err != nil || r.Date != "2026-10-02" {
		t.Errorf("Saturday: %+v %v", r, err)
	}

	// a long-past day NBP skipped: the table before it is the right one
	at("2026-11-25 09:00")
	answer("2026-10-01")
	if r, err := testNBP(url, t.TempDir(), &now).Rate("EUR", revenue); err != nil || r.Date != "2026-10-01" {
		t.Errorf("weeks later: %+v %v", r, err)
	}
}

// An older table than the due one means "not out yet" for three days after
// the due day and is the right one from the fourth. For revenue on Monday
// 5 October the due table is Friday 2 October's, and NBP answers with Thursday's.
func TestRateOldTableWindow(t *testing.T) {
	body := `{"rates":[{"no":"189/A/NBP/2026","effectiveDate":"2026-10-01","mid":4.27}]}`
	url := fakeNBP(t, &body, nil)
	revenue := day(t, "2026-10-05")

	// 5 October is 3 days after the due table's day
	now := warsawTime(t, "2026-10-05 09:00")
	if _, err := testNBP(url, t.TempDir(), &now).Rate("EUR", revenue); err == nil {
		t.Error("3 days after the due day, an older table must not be used")
	}

	// 6 October is 4 days after it
	now = warsawTime(t, "2026-10-06 09:00")
	if r, err := testNBP(url, t.TempDir(), &now).Rate("EUR", revenue); err != nil || r.Date != "2026-10-01" {
		t.Errorf("4 days after the due day: %+v %v", r, err)
	}
}

// NBP answers 404 when no table falls in the range asked for.
func TestRateNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)

	_, err := testNBP(srv.URL, t.TempDir(), afterwards).Rate("EUR", day(t, "2026-10-31"))
	if err == nil || !strings.Contains(err.Error(), "NBP has no EUR rate in the 10 days before 2026-10-31") {
		t.Errorf("got %v", err)
	}
}

// threeTables is an NBP reply that ends on the table of 30 October 2026.
var threeTables = new(`{"table":"A","currency":"euro","code":"EUR","rates":[
	{"no":"210/A/NBP/2026","effectiveDate":"2026-10-28","mid":4.2501},
	{"no":"211/A/NBP/2026","effectiveDate":"2026-10-29","mid":4.2512},
	{"no":"212/A/NBP/2026","effectiveDate":"2026-10-30","mid":4.3955}]}`)

// afterwards is a time when every table the tests ask for is long out.
var afterwards = new(time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC))

// fakeNBP serves *body as NBP's reply, read at each request, and records the
// path of every request in calls when it is not nil. It returns the base URL.
func fakeNBP(t *testing.T, body *string, calls *[]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls != nil {
			*calls = append(*calls, r.URL.Path)
		}

		_, _ = w.Write([]byte(*body))
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}

// testNBP is a client of the NBP at url, caching in dir, whose clock reads *now.
func testNBP(url, dir string, now *time.Time) Client {
	return Client{
		BaseURL:   url,
		Dir:       dir,
		UserAgent: "test",
		Now:       func() time.Time { return *now },
	}
}

// warsawTime parses "2026-10-02 12:30" as Warsaw time.
func warsawTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, calendar.Warsaw)
	if err != nil {
		t.Fatal(err)
	}

	return v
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
