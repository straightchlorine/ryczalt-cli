package main

import (
	"slices"
	"testing"
)

func TestParseAws(t *testing.T) {
	out := "(dryrun) upload: 2026-11/a.pdf to s3://inv/2026-11/a.pdf\n" +
		"delete: s3://inv/2026-10/old.pdf\n" +
		"upload: ../s3://inv/x to s3://inv/y to s3://inv/2026-11/b.pdf\n" +
		"upload: a.pdf to s3://other/a.pdf\n" +
		"warning: skipping a file\n" +
		"\n"

	res := parseAws(out, "inv")
	wantFiles := []r2File{{"upload", "2026-11/a.pdf"}, {"delete", "2026-10/old.pdf"}, {"upload", "2026-11/b.pdf"}}
	if !slices.Equal(res.files, wantFiles) {
		t.Errorf("files: got %v, want %v", res.files, wantFiles)
	}

	wantOther := []string{"upload: a.pdf to s3://other/a.pdf", "warning: skipping a file", ""}
	if !slices.Equal(res.other, wantOther) {
		t.Errorf("other: got %q, want %q", res.other, wantOther)
	}

	if res.count("upload") != 2 || res.count("delete") != 1 {
		t.Errorf("counts: %d uploads, %d deletes", res.count("upload"), res.count("delete"))
	}
}
