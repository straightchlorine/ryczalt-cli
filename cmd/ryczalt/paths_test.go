package main

import (
	"math/big"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
)

func TestXDGPath(t *testing.T) {
	t.Setenv("HOME", "/home/jan")
	t.Setenv("XDG_CACHE_HOME", "")

	if got := xdgPath("XDG_CACHE_HOME", ".cache", "ryczalt"); got != "/home/jan/.cache/ryczalt" {
		t.Errorf("home: %q", got)
	}

	t.Setenv("XDG_CACHE_HOME", "/var/cache")
	if got := xdgPath("XDG_CACHE_HOME", ".cache", "ryczalt"); got != "/var/cache/ryczalt" {
		t.Errorf("variable: %q", got)
	}

	// no home directory: nothing relative to the working directory
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if got := xdgPath("XDG_CACHE_HOME", ".cache", "ryczalt"); got != "" {
		t.Errorf("no home: %q", got)
	}
}

// A relative XDG_CONFIG_HOME or XDG_CACHE_HOME is ignored, as the XDG spec says.
func TestXDGPathIgnoresARelativeVariable(t *testing.T) {
	t.Setenv("HOME", "/home/jan")

	cases := []struct{ envVar, fallback, want string }{
		{"XDG_CONFIG_HOME", ".config", "/home/jan/.config/ryczalt.conf"},
		{"XDG_CACHE_HOME", ".cache", "/home/jan/.cache/ryczalt.conf"},
	}

	for _, c := range cases {
		t.Setenv(c.envVar, "relative/dir")

		if got := xdgPath(c.envVar, c.fallback, "ryczalt.conf"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.envVar, got, c.want)
		}
	}
}

// The config is -c, else $RYCZALT_CONFIG, else the file under $XDG_CONFIG_HOME.
func TestConfigPathPrecedence(t *testing.T) {
	t.Setenv("HOME", "/home/jan")
	t.Setenv("XDG_CONFIG_HOME", "/xdg")

	cases := []struct{ name, flag, env, want string }{
		{"the flag wins", "/flag.conf", "/env.conf", "/flag.conf"},
		{"the variable next", "", "/env.conf", "/env.conf"},
		{"the XDG folder last", "", "", "/xdg/ryczalt.conf"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("RYCZALT_CONFIG", c.env)

			if got, err := configPath(c.flag); err != nil || got != c.want {
				t.Errorf("got %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

// Without a home directory the config and the rate cache have no place, and
// the commands say so instead of reading or writing in the working directory.
func TestNoHomeDirectory(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	t.Setenv("HOME", "")
	t.Setenv("RYCZALT_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")

	cfg := writeConfig(t, work)

	if _, err := loadConfig(""); err == nil || !strings.Contains(err.Error(), "the home directory is unknown") {
		t.Errorf("config: %v", err)
	}

	if _, err := run(t, cmdInit, "/srv/invoices"); err == nil || !strings.Contains(err.Error(), "the home directory is unknown") {
		t.Errorf("init: %v", err)
	}

	if _, err := run(t, cmdInit, "~/invoices"); err == nil || !strings.Contains(err.Error(), "the home directory is unknown") ||
		strings.Contains(err.Error(), "must be an absolute path") {
		t.Errorf("init with ~: %v", err)
	}

	// the config given by hand: without a cache directory it still loads, as
	// only a foreign-currency invoice needs the cache
	c, err := loadConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	inv := archive.Invoice{
		Number:     "INV-1",
		Issued:     time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		ServiceEnd: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC),
		Currency:   "PLN",
		Total:      big.NewRat(1000, 1),
	}

	// 1000 PLN is 100000 grosze, with no rate to look up
	if g, _, err := plnLookup(c)(inv); err != nil || g != 100000 {
		t.Errorf("PLN invoice: %d grosze, %v", g, err)
	}

	inv.Currency = "EUR"
	if _, _, err := plnLookup(c)(inv); err == nil ||
		!strings.Contains(err.Error(), "NBP rate cache") || !strings.Contains(err.Error(), "XDG_CACHE_HOME") {
		t.Errorf("EUR invoice: %v", err)
	}
}
