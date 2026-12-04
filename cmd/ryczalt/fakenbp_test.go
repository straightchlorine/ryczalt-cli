package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/tax"
)

// serveNBP serves handler as the NBP API for the test and points nbpURL at it.
func serveNBP(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)

	old := nbpURL
	nbpURL = srv.URL
	t.Cleanup(func() { nbpURL = old; srv.Close() })
}

// nbpRangeEnd is the last day of the range a lookup path asks for (eur/FROM/TO).
func nbpRangeEnd(path string) string {
	return strings.Split(strings.Trim(path, "/"), "/")[2]
}

// nbpFlatRate writes the answer of fakeNBPFlat for the range in path: one rate
// of 4.0000, published on the last day asked for.
func nbpFlatRate(w http.ResponseWriter, path string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"rates": []map[string]any{
		{"no": "001/A/NBP/2026", "effectiveDate": nbpRangeEnd(path), "mid": 4.0},
	}})
}

// fakeNBPFlat serves a rate of 4.0000 for every EUR lookup, published on the
// last day asked for.
func fakeNBPFlat(t *testing.T) {
	t.Helper()
	serveNBP(t, func(w http.ResponseWriter, r *http.Request) { nbpFlatRate(w, r.URL.Path) })
}

// fakeNBPDownFor serves like fakeNBPFlat, but with a server error for the
// range that ends on day to: the one invoice whose rate comes from there has
// no rate.
func fakeNBPDownFor(t *testing.T, to string) {
	t.Helper()
	serveNBP(t, func(w http.ResponseWriter, r *http.Request) {
		if nbpRangeEnd(r.URL.Path) == to {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}

		nbpFlatRate(w, r.URL.Path)
	})
}

// fakeNBP serves three EUR rates of late October 2026, the last 4.3955 from
// table 212/A of the 30th, and records the path of every request in calls.
func fakeNBP(t *testing.T, calls *[]string) {
	t.Helper()
	serveNBP(t, func(w http.ResponseWriter, r *http.Request) {
		*calls = append(*calls, r.URL.Path)
		_, _ = w.Write([]byte(`{"table":"A","currency":"euro","code":"EUR","rates":[
			{"no":"210/A/NBP/2026","effectiveDate":"2026-10-28","mid":4.2501},
			{"no":"211/A/NBP/2026","effectiveDate":"2026-10-29","mid":4.2512},
			{"no":"212/A/NBP/2026","effectiveDate":"2026-10-30","mid":4.3955}]}`))
	})
}

// testNBP is a client of the fake NBP a test has set up, caching in dir.
func testNBP(dir string) nbp.Client {
	return nbp.Client{
		BaseURL:   nbpURL,
		Dir:       dir,
		UserAgent: "test",
		Now:       func() time.Time { return clock() },
	}
}

// testPLN converts invoices at the fake NBP a test has set up, with a cache
// folder of its own.
func testPLN(t *testing.T, c config.Config) tax.PLNFunc {
	t.Helper()
	client := testNBP(t.TempDir())

	return func(inv archive.Invoice) (int64, nbp.Rate, error) {
		return tax.RevenuePLN(inv, c.RevenueBasis, client.Rate)
	}
}
