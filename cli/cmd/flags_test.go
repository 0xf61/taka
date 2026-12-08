package cmd

import (
	"flag"
	"testing"
)

func TestParseFlagsInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	out := fs.String("o", "", "out")
	all := fs.Bool("all", false, "all")
	inc := fs.Bool("include-cache", false, "cache")

	args := []string{"mybox", "-o", "out.tar.gz", "--include-cache", "--all"}
	if err := parseFlagsInterspersed(fs, args); err != nil {
		t.Fatalf("parseFlagsInterspersed: %v", err)
	}
	if fs.NArg() != 1 || fs.Arg(0) != "mybox" {
		t.Fatalf("got positional args %v, want [mybox]", fs.Args())
	}
	if *out != "out.tar.gz" || !*all || !*inc {
		t.Fatalf("got out=%q all=%v inc=%v", *out, *all, *inc)
	}
}
