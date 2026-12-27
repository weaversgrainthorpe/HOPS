package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// `hops --version` prints the version alone, as hops-helper --version does, and stops: no server, no data folder.
func TestVersionOptionPrintsTheVersionAndStops(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	oldFlags, oldArgs, oldOut := flag.CommandLine, os.Args, os.Stdout
	t.Cleanup(func() { flag.CommandLine, os.Args, os.Stdout = oldFlags, oldArgs, oldOut })

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// PanicOnError: a HOPS without the option stops here instead of starting a server.
	flag.CommandLine = flag.NewFlagSet("hops", flag.PanicOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args, os.Stdout = []string{"hops", "--data", data, "--version"}, w

	restart := run()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if restart || string(out) != version.String()+"\n" {
		t.Errorf("--version printed %q (restart %v), want %q", out, restart, version.String()+"\n")
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("--version touched the data folder: %v", err)
	}
}
