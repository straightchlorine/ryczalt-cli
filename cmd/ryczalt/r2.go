package main

import (
	"os"
	"os/exec"
	"strings"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
)

// syncExcludes keep Syncthing's own files out of the off-site copy.
var syncExcludes = []string{".stfolder", ".stignore", ".stversions/*", "*/.stversions/*", "*.sync-conflict-*"}

// syncOpts are the choices of a push to R2.
type syncOpts struct {
	Delete bool // also remove from R2 what the archive lost
	DryRun bool // say what would be copied, copy nothing
}

// syncArgs is the aws command line that pushes the archive to R2.
func syncArgs(c config.Config, o syncOpts) []string {
	a := []string{"s3", "sync", c.Archive, "s3://" + c.R2.Bucket + "/"}
	if c.R2.Profile != "" {
		a = append(a, "--profile", c.R2.Profile)
	}
	if c.R2.Endpoint != "" {
		a = append(a, "--endpoint-url", c.R2.Endpoint)
	}

	for _, x := range syncExcludes {
		a = append(a, "--exclude", x)
	}

	// pushToR2 reads the output; progress lines would land between the files
	a = append(a, "--no-progress")

	if o.Delete {
		a = append(a, "--delete")
	}
	if o.DryRun {
		a = append(a, "--dryrun")
	}

	return a
}

// r2File is one file aws reported: the verb, upload or delete, and its key.
type r2File struct{ verb, key string }

// r2Result is what a push to R2 reported: the files in the order aws named
// them, the lines it wrote that are not about a file, and how it ended.
type r2Result struct {
	files []r2File
	other []string
	err   error
}

// count is how many files aws reported with the verb.
func (r r2Result) count(verb string) int {
	n := 0
	for _, f := range r.files {
		if f.verb == verb {
			n++
		}
	}

	return n
}

// runAws runs aws s3 sync and returns what it wrote to stdout, and how it ended.
func runAws(c config.Config, o syncOpts) (string, error) {
	cmd := exec.Command("aws", syncArgs(c, o)...)
	cmd.Stderr = os.Stderr

	// The report is printed once aws has ended, so a long copy shows nothing until then.
	out, err := cmd.Output()

	return string(out), err
}

// parseAws reads the output of aws s3 sync. aws reports a file as "upload:
// PATH to s3://BUCKET/KEY", with PATH counted from the working directory. A
// delete is "delete: s3://BUCKET/KEY". A dry run prefixes each line with
// "(dryrun) ". A line that is not about a file in the bucket is kept as aws
// wrote it.
func parseAws(out, bucketName string) r2Result {
	bucket := "s3://" + bucketName + "/"
	var res r2Result

	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		verb, rest, _ := strings.Cut(strings.TrimPrefix(line, "(dryrun) "), ": ")

		// a local path may hold the bucket text itself: the key follows the last one
		var key string
		var inBucket bool
		if verb == "upload" {
			if i := strings.LastIndex(rest, " to "+bucket); i >= 0 {
				key, inBucket = rest[i+len(" to "+bucket):], true
			}
		} else {
			key, inBucket = strings.CutPrefix(rest, bucket)
		}

		if (verb != "upload" && verb != "delete") || !inBucket {
			res.other = append(res.other, line)
			continue
		}

		res.files = append(res.files, r2File{verb, key})
	}

	return res
}

// pushToR2 copies the archive up; it never pulls, so the archive stays the
// original and R2 the copy.
func pushToR2(c config.Config, o syncOpts) r2Result {
	out, err := runAws(c, o)
	res := parseAws(out, c.R2.Bucket)
	res.err = err

	return res
}
