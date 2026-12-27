package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// The search for every HOPS on a computer knows each of HOPS's own commands: one it doesn't know would be taken, while
// it runs, for another HOPS that serves dashboards.
func TestEverySubcommandIsKnownToTheSearch(t *testing.T) {
	if len(subcommands) < 2 {
		t.Fatalf("only %d commands are listed", len(subcommands))
	}
	for name := range subcommands {
		if hopsfind.Serves([]string{name}) || hopsfind.Serves([]string{"--data", "/srv/data", name}) {
			t.Errorf("hops %s: add it to hopsfind's commands", name)
		}
	}
	if !hopsfind.Serves([]string{"--data", "/srv/data"}) {
		t.Error("HOPS started to serve dashboards isn't known as that")
	}

	// A command is only ever reached through the list.
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 10 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(b); !strings.HasSuffix(f, "_test.go") && (strings.Contains(text, "flag.Arg(0) ==") || strings.Contains(text, "switch flag.Arg(0)")) {
			t.Errorf("%s runs a command that isn't in subcommands", f)
		}
	}
}
