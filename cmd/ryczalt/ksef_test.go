package main

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
)

// A failed selfcheck makes check exit 1, and a bin= that names no program is an error.
func TestCheckRunsKsefSelfcheck(t *testing.T) {
	ksef := fakeTool(t, "ksef", `echo "ran $* KSEF_CONFIG=$KSEF_CONFIG"; exit "$KSEF_EXIT"`)
	root := archivetest.WriteTree(t, map[string]string{
		"2026-02/ksef-INV-02.xml":     archivetest.FA("INV-02", "2026-02-01", "2026-01-31"),
		"2026-02/ksef-INV-02.upo.xml": archivetest.UPO([2]string{"INV-02", "K-02"}),
	})

	cfg := writeConfig(t, root, "[ksef]\nbin="+ksef+"\nconfig=/etc/ksef.conf\n")

	t.Setenv("KSEF_EXIT", "0")
	out, err := run(t, cmdCheck, "-c", cfg)
	if want := "\n\nksef selfcheck\nran selfcheck KSEF_CONFIG=/etc/ksef.conf\n"; err != nil || !strings.HasSuffix(out, want) {
		t.Errorf("check: %v\n%s", err, out)
	}

	t.Setenv("KSEF_EXIT", "1")
	if _, err := run(t, cmdCheck, "-c", cfg); !errors.Is(err, errFailed) {
		t.Errorf("a failed selfcheck: want errFailed, got %v", err)
	}

	cfg = writeConfig(t, root, "[ksef]\nbin=/nonexistent/ksef\n")
	if _, err := run(t, cmdCheck, "-c", cfg); err == nil || !strings.Contains(err.Error(), "/nonexistent/ksef not found") {
		t.Errorf("a wrong bin=: got %v", err)
	}
}

func TestKsefSettings(t *testing.T) {
	t.Setenv("CONFIG_OUT", "config=/x/ksef.conf\nenv=demo\nnip=5260250274\nksef_token=set\n"+
		"cache_dir=/x/cache\nconvert_options=--note a=b --paid\n")
	ksef := fakeKsef(t, "")

	got := ksefSettings(config.Config{Ksef: config.Ksef{Bin: ksef}})
	want := map[string]string{
		"config": "/x/ksef.conf", "env": "demo", "nip": "5260250274", "ksef_token": "set",
		"cache_dir": "/x/cache", "convert_options": "--note a=b --paid",
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	// the config= of ryczalt's [ksef] is what ksef-cli reads
	t.Setenv("CONFIG_OUT", "")
	script := fakeTool(t, "ksef", `echo "config=$KSEF_CONFIG"`)
	if got := ksefSettings(config.Config{Ksef: config.Ksef{Bin: script, Config: "/y/ksef.conf"}}); got["config"] != "/y/ksef.conf" {
		t.Errorf("KSEF_CONFIG not passed: %v", got)
	}

	// a ksef-cli too old for the command, or one that refuses the config, gives no settings
	exits := []string{"2", "1"}
	for _, exit := range exits {
		t.Setenv("CONFIG_EXIT", exit)
		t.Setenv("CONFIG_OUT", "env=prod\n")
		if got := ksefSettings(config.Config{Ksef: config.Ksef{Bin: ksef}}); got != nil {
			t.Errorf("exit %s: got %v, want nothing", exit, got)
		}
	}

	if got := ksefSettings(config.Config{Ksef: config.Ksef{Bin: "/nonexistent/ksef"}}); got != nil {
		t.Errorf("no ksef-cli: got %v, want nothing", got)
	}
}

func TestKsefSendArgs(t *testing.T) {
	inv := archive.Invoice{Currency: "EUR", ServiceEnd: day(t, "2026-10-31")}

	got := ksefSendArgs(inv, nbp.Rate{Mid: "4.2322"}, "in.json", "out.xml")
	want := []string{"convert", "--send", "--sale-date", "2026-10-31", "--rate", "4.2322", "in.json", "out.xml"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	inv.Currency = "PLN"
	got = ksefSendArgs(inv, nbp.Rate{}, "in.json", "out.xml")
	want = []string{"convert", "--send", "--sale-date", "2026-10-31", "in.json", "out.xml"}
	if !slices.Equal(got, want) {
		t.Errorf("PLN: got %v, want %v", got, want)
	}
}

// A ksef config that does not answer in time is stopped, and the error says so.
func TestKsefConfigTimesOut(t *testing.T) {
	old := ksefConfigTimeout
	ksefConfigTimeout = 50 * time.Millisecond
	t.Cleanup(func() { ksefConfigTimeout = old })

	ksef := fakeTool(t, "ksef", "exec sleep 5\n")

	_, err := ksefConfig(config.Config{Ksef: config.Ksef{Bin: ksef}})
	if err == nil || err.Error() != "ksef config did not answer in 50ms" {
		t.Errorf("got %v", err)
	}
}

// A ksef that cannot start is not reported as one too old for the config command.
func TestKsefConfigThatCannotStart(t *testing.T) {
	ksef := fakeTool(t, "ksef", "")
	if err := os.Chmod(ksef, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := ksefConfig(config.Config{Ksef: config.Ksef{Bin: ksef}})

	var missing *ksefMissing
	var exited *exec.ExitError
	if err == nil || errors.As(err, &missing) || errors.As(err, &exited) || !strings.Contains(err.Error(), "ksef config failed") {
		t.Errorf("got %v", err)
	}
}
