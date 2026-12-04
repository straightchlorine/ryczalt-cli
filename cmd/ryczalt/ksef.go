package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/nbp"
)

// ksefCommand is ksef-cli with args: the binary the config names, else ksef
// on PATH, and the config file it names, as KSEF_CONFIG.
func ksefCommand(c config.Config, args ...string) *exec.Cmd {
	return ksefCommandContext(context.Background(), c, args...)
}

// ksefCommandContext is ksefCommand that ends when ctx does.
func ksefCommandContext(ctx context.Context, c config.Config, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, cmp.Or(c.Ksef.Bin, "ksef"), args...)
	if c.Ksef.Config != "" {
		cmd.Env = append(os.Environ(), "KSEF_CONFIG="+c.Ksef.Config)
	}

	return cmd
}

// ksefMissing is the error for a ksef-cli binary that is not there.
type ksefMissing struct{ path string }

func (e *ksefMissing) Error() string { return notFoundText(e.path, "set") }

// notFoundText is the error for the ksef-cli binary at path that is not there;
// verb says what to do with bin= in [ksef].
func notFoundText(path, verb string) string {
	return path + " not found: install ksef-cli, or " + verb + " bin= in [ksef]"
}

// isNotFound says whether err means the program to run is not there.
func isNotFound(err error) bool {
	var notFound *exec.Error

	return errors.As(err, &notFound) || errors.Is(err, fs.ErrNotExist)
}

// ksefConfigTimeout is how long ksef config may take; a ksef-cli that waits for
// input or the network would otherwise hold up every send.
var ksefConfigTimeout = 10 * time.Second

// ksefSettings is the settings ksef-cli would use, by key, or nil when
// ksefConfig fails; ksef-cli reports its own problems when it is used.
func ksefSettings(c config.Config) map[string]string {
	settings, _ := ksefConfig(c)
	return settings
}

// ksefConfig runs ksef config and returns the settings ksef-cli would use, by
// key. A missing binary gives *ksefMissing. When ksef exits non-zero, the error
// carries what it printed, as it does for a ksef-cli too old to have the
// command. A ksef that does not answer in ten seconds is stopped.
func ksefConfig(c config.Config) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ksefConfigTimeout)
	defer cancel()

	cmd := ksefCommandContext(ctx, c, "config")
	cmd.WaitDelay = time.Second // a child that keeps the pipe open must not outlast the stop

	out, err := cmd.Output()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("ksef config did not answer in %s", ksefConfigTimeout)
	}
	if isNotFound(err) {
		return nil, &ksefMissing{cmd.Path}
	}

	var failed *exec.ExitError
	if errors.As(err, &failed) {
		printed := strings.TrimSpace(string(out) + string(failed.Stderr))
		return nil, fmt.Errorf("ksef config failed (%w), it printed: %+q", err, printed)
	}

	if err != nil {
		return nil, fmt.Errorf("ksef config failed: %w", err)
	}

	settings := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if k, v, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "="); ok {
			settings[k] = v
		}
	}

	return settings, nil
}

// ksefSelfcheck runs ksef selfcheck after ryczalt check, so that one command
// also says whether KSeF still takes the token. It does nothing when no ksef
// is on PATH, but a bin= in [ksef] that cannot be found is an error.
func ksefSelfcheck(c config.Config) error {
	_, err := exec.LookPath(cmp.Or(c.Ksef.Bin, "ksef"))
	if err != nil && c.Ksef.Bin != "" {
		return errors.New(notFoundText(c.Ksef.Bin, "fix"))
	}

	if err != nil {
		return nil
	}

	w := newReport(os.Stdout)
	w.printf("\n%s\n", paint(w, bold, "ksef selfcheck"))
	if err := w.flush(); err != nil {
		return err
	}

	cmd := ksefCommand(c, "selfcheck")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr

	var failed *exec.ExitError
	if err := cmd.Run(); errors.As(err, &failed) {
		return errFailed // ksef has said what is wrong
	} else if err != nil {
		return fmt.Errorf("ksef: %w", err)
	}

	return nil
}

// runKsefSend runs ksef with the arguments of a send on the terminal, where
// it asks before it sends.
func runKsefSend(c config.Config, args []string) error {
	cmd := ksefCommand(c, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	err := cmd.Run()
	if err == nil {
		return nil
	}

	if isNotFound(err) {
		return &ksefMissing{cmd.Path}
	}

	var failed *exec.ExitError
	if errors.As(err, &failed) {
		return fmt.Errorf("ksef: %w; ksef-cli's lines above say what happened", err)
	}

	return fmt.Errorf("ksef: %w", err)
}

// ksefSendArgs is the command line of ksef that converts the draft src to the
// FA(3) out and sends it.
func ksefSendArgs(inv archive.Invoice, rate nbp.Rate, src, out string) []string {
	args := []string{"convert", "--send", "--sale-date", inv.ServiceEnd.Format(time.DateOnly)}
	if inv.Currency != "PLN" {
		args = append(args, "--rate", rate.Mid)
	}

	return append(args, src, out)
}
