package main

import (
	"os"
	"testing"
)

func TestTagWidth(t *testing.T) {
	// not a terminal, so no colour codes
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })

	cases := map[string]string{"OK": "[  OK  ]", "WARN": "[ WARN ]", "FAIL": "[ FAIL ]", "SKIPPED": "[SKIPPED]"}

	for word, want := range cases {
		if got := tag(f, yellow, word); got != want {
			t.Errorf("tag(%q) = %q, want %q", word, got, want)
		}
	}
}
