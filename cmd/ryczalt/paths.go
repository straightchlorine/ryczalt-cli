package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// configPath is -c if given, else $RYCZALT_CONFIG, else
// $XDG_CONFIG_HOME/ryczalt.conf (~/.config/ryczalt.conf when that is unset or empty).
// It is a usage error when none is set and the home directory is unknown.
func configPath(flag string) (string, error) {
	if p := cmp.Or(flag, os.Getenv("RYCZALT_CONFIG")); p != "" {
		return p, nil
	}

	p := xdgPath("XDG_CONFIG_HOME", ".config", "ryczalt.conf")
	if p == "" {
		return "", usagef("no place for the config: the home directory is unknown; " +
			"give -c, or set RYCZALT_CONFIG or XDG_CONFIG_HOME")
	}

	return p, nil
}

// loadConfig reads the config configPath names. It is a usage error (exit 2) when
// the file is unreadable, invalid or the archive is not a folder, and exit 3 for
// an unsupported setup.
func loadConfig(flag string) (config.Config, error) {
	path, err := configPath(flag)
	if err != nil {
		return config.Config{}, err
	}

	b, err := os.ReadFile(path)
	if err != nil {
		return config.Config{}, usagef("%w; start from ryczalt.conf.example", err)
	}

	c, err := config.Parse(bytes.NewReader(b))
	if err != nil {
		code := 2
		if errors.Is(err, config.ErrUnsupported) {
			code = 3
		}
		return c, exitError{code, fmt.Errorf("%s:\n%w", path, err)}
	}

	if st, err := os.Stat(c.Archive); err != nil || !st.IsDir() {
		return c, usagef("%s: archive %s is not a folder", path, c.Archive)
	}

	return c, nil
}

// xdgPath is $envVar/name, or ~/fallback/name when the variable is unset, empty
// or not an absolute path, as the XDG spec says. It returns "" when the home
// directory is unknown too, so that nothing is read or written relative to the
// working directory.
func xdgPath(envVar, fallback, name string) string {
	dir := os.Getenv(envVar)
	if !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, fallback)
	}

	return filepath.Join(dir, name)
}

// cacheDir is where ryczalt keeps what it fetched: $XDG_CACHE_HOME/ryczalt, or
// ~/.cache/ryczalt. It is "" when the home directory is unknown.
func cacheDir() string { return xdgPath("XDG_CACHE_HOME", ".cache", "ryczalt") }
