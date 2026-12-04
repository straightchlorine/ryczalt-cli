package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// cmdAdd puts documents (the invoice PDF, a contract, a ZUS receipt) into
// a month folder: the newest invoice's by default. --move deletes the
// originals, so it asks first, unless --yes.
func cmdAdd(args []string) error {
	flags, cfgFlag := commandFlags("add")
	monthFlag := flags.String(
		"month",
		"",
		"month `FOLDER`, e.g. 2026-12 (default: the newest invoice's)",
	)

	var move bool
	flags.BoolVar(&move, "move", false, "move the files instead of copying them")
	flags.BoolVar(&move, "m", false, "short for --move")
	yes := yesFlag(flags)

	flags.Usage = func() {
		fmt.Fprintln(
			os.Stderr,
			"usage: ryczalt add [-c CONFIG] [--month YYYY-MM] [--move|-m] [--yes|-y] FILE...",
		)
	}

	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}

	if flags.NArg() == 0 {
		flags.Usage()
		return usagef("no files given")
	}

	c, err := loadConfig(*cfgFlag)
	if err != nil {
		return err
	}

	folder, err := addFolder(c, *monthFlag)
	if err != nil {
		return err
	}

	dir := filepath.Join(c.Archive, folder)
	if err := checkAdd(flags.Args(), dir); err != nil {
		return err
	}

	if move {
		noun := "files"
		if flags.NArg() == 1 {
			noun = "file"
		}

		moved, err := confirmDelete(fmt.Sprintf("move %d %s into %s, deleting the originals?", flags.NArg(), noun, folder), *yes)
		if errors.Is(err, errNoTerminal) {
			return usagef("--move deletes the originals and asks first, and there is no terminal to ask on; " +
				"run it from a terminal, or pass --yes")
		}
		if err != nil {
			return err
		}

		if !moved {
			w := newReport(os.Stdout)
			w.println(tag(w, cyan, "INFO"), "nothing moved; without --move the files are copied")

			return w.flush()
		}
	}

	dsts, addErr := addFiles(flags.Args(), dir, move)

	verb := "copied"
	if move {
		verb = "moved"
	}

	w := newReport(os.Stdout)
	for _, dst := range dsts {
		w.printf("%s %s %s\n", tag(w, green, "OK"), verb, dst)
	}

	if addErr != nil {
		_ = w.flush() // the error of the failed file is the one to report

		return addErr
	}

	return w.flush()
}

// addFolder is the month folder that documents go into: month, or by default
// the newest invoice's.
func addFolder(c config.Config, month string) (string, error) {
	folder := month
	if folder == "" {
		invs, _, err := archive.Read(c.Archive, c.NIP)
		if err != nil {
			return "", err
		}
		if len(invs) == 0 {
			return "", usagef("no invoice in the archive yet; give --month")
		}
		folder = invs[len(invs)-1].Issued.Format("2006-01")
	}

	if !archive.IsMonthFolder(folder) {
		return "", usagef("--month %q is not like 2026-12", folder)
	}

	return folder, nil
}

// checkAdd refuses before anything is copied when a source is not a regular file, two sources share a name, or a name is already in dir.
func checkAdd(srcs []string, dir string) error {
	taken := map[string]string{} // base name -> the source that claims it
	for _, src := range srcs {
		if first, ok := taken[filepath.Base(src)]; ok {
			return fmt.Errorf("%s and %s have the same name; add them one at a time", first, src)
		}
		taken[filepath.Base(src)] = src

		st, err := os.Stat(src)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%s is not a file", src)
		}

		if _, err := os.Stat(filepath.Join(dir, filepath.Base(src))); err == nil {
			return fmt.Errorf(
				"%s already exists, leaving it alone",
				filepath.Join(dir, filepath.Base(src)),
			)
		}
	}

	return nil
}

// addFiles copies each source into dir, creating it, and removes the source
// when move is set. It returns the new paths. On an error it returns the paths
// finished before the failing file along with it.
func addFiles(srcs []string, dir string, move bool) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	var dsts []string
	for _, src := range srcs {
		dst := filepath.Join(dir, filepath.Base(src))
		if err := copyFile(src, dst); err != nil {
			return dsts, err
		}

		if move {
			if err := os.Remove(src); err != nil {
				return dsts, fmt.Errorf("copied to %s, but could not remove %s: %w", dst, src, err)
			}
		}

		dsts = append(dsts, dst)
	}

	return dsts, nil
}

// copyFile copies src to a new dst (never over an existing one), keeps the
// modification time, and checks the size before it counts as done.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only

	st, err := in.Stat()
	if err != nil {
		return err
	}

	err = createNew(dst, 0o644, func(out *os.File) error {
		n, err := io.Copy(out, in)
		if err == nil && n != st.Size() {
			err = fmt.Errorf("copied %d of %d bytes", n, st.Size())
		}

		return err
	})
	if err != nil {
		return err
	}

	return os.Chtimes(dst, clock(), st.ModTime())
}
