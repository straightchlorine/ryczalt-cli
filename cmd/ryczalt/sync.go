package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archive"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// printR2 reports a push to R2: a count and the keys. It returns the failure
// of aws, if any, after the report.
func printR2(c config.Config, o syncOpts, res r2Result) error {
	w := newReport(os.Stdout)
	for _, line := range res.other {
		w.println(line) // lines that are not about a file are printed as aws wrote them
	}

	uploadVerb, deleteVerb := "uploaded", "deleted"
	if o.DryRun {
		uploadVerb, deleteVerb = "to upload", "to delete"
	}

	label := tag(w, green, "OK")
	switch {
	case res.err != nil:
		label = tag(w, red, "FAIL")
	case o.DryRun:
		label = tag(w, cyan, "INFO") + " dry run,"
	}

	w.printf("%s R2 bucket %s: %d %s", label, c.R2.Bucket, res.count("upload"), uploadVerb)
	if o.Delete {
		w.printf(", %d %s", res.count("delete"), deleteVerb)
	}

	w.println()
	for _, f := range res.files {
		w.println("  " + f.verb + "  " + f.key)
	}

	if err := w.flush(); err != nil {
		return err
	}

	if res.err != nil {
		return fmt.Errorf("aws s3 sync: %w", res.err)
	}

	return nil
}

// syncToR2 pushes the archive to R2 and reports it.
func syncToR2(c config.Config, o syncOpts) error {
	return printR2(c, o, pushToR2(c, o))
}

// cmdSync copies the archive to the [r2] bucket. It refuses without a bucket,
// and while a session key sits in clear text in the archive. --delete asks
// before it deletes, unless --dry-run or --yes.
func cmdSync(args []string) error {
	flags, cfgFlag := commandFlags("sync")
	del := flags.Bool("delete", false, "also delete from R2 what is gone from the archive")
	dry := flags.Bool("dry-run", false, "show what would be copied")
	yes := yesFlag(flags)

	if err := parseFlags(flags, args); err != nil {
		return usagef("%w", err)
	}
	if flags.NArg() > 0 {
		return usagef("usage: ryczalt sync [-c CONFIG] [--delete] [--dry-run] [--yes|-y]")
	}

	c, err := loadConfig(*cfgFlag)
	if err != nil {
		return err
	}
	if c.R2.Bucket == "" {
		return usagef("no [r2] bucket in the config; sync has nowhere to go")
	}

	if *del {
		if err := requireMonthFolder(c.Archive); err != nil {
			return err
		}
	}

	keys, err := uploadBlockers(c)
	if err != nil {
		return fmt.Errorf("not uploading, %w", err)
	}
	if len(keys) > 0 {
		return fmt.Errorf("not uploading, a session key would go to R2 in clear text:\n  %s",
			strings.Join(keys, "\n  "))
	}

	if *del && !*dry {
		deleted, err := confirmDelete("delete from the bucket the files that are not in the archive?", *yes)
		if errors.Is(err, errNoTerminal) {
			return usagef("--delete asks before it deletes, and there is no terminal to ask on; " +
				"run it from a terminal, or pass --yes")
		}
		if err != nil {
			return err
		}

		if !deleted {
			w := newReport(os.Stdout)
			w.println(tag(w, cyan, "INFO"), "nothing deleted")

			return w.flush()
		}
	}

	return syncToR2(c, syncOpts{Delete: *del, DryRun: *dry})
}

// requireMonthFolder is an error when the archive holds no YYYY-MM folder:
// --delete would then make the bucket match an archive that is empty or on an
// unmounted disk.
func requireMonthFolder(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}

	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return archive.IsMonthFolder(e.Name()) }) {
		return usagef("the archive at %s holds no YYYY-MM folder; refusing --delete, which would empty the bucket", root)
	}

	return nil
}
