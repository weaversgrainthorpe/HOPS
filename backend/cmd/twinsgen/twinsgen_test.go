package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The browser's copies of the server's lists (frontend/src/lib/generated) are exactly what the
// generator writes today: a Go list changed without `npm run twins` fails here (and in the
// twins-generated guard), so the two sides can never drift (direction item 5c).
func TestGeneratedFilesAreCurrent(t *testing.T) {
	files, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("the generator wrote no files")
	}
	problems, err := Compare(files, filepath.Join("..", "..", "..", GeneratedDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// Compare finds every way a folder differs from the generator's output: a file that differs, a
// file that is missing, and a generated-looking file the generator no longer writes.
func TestCompareFindsEveryDifference(t *testing.T) {
	dir := t.TempDir()
	want := map[string]string{"a.ts": "A\n", "b.ts": "B\n"}
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte("A changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.ts"), []byte(Header+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A test file beside the generated ones is not the generator's and is left alone.
	if err := os.WriteFile(filepath.Join(dir, "x.test.ts"), []byte("test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := Compare(want, dir)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(problems)
	got := strings.Join(problems, "\n")
	for _, part := range []string{"a.ts differs", "b.ts is missing", "old.ts is not written"} {
		if !strings.Contains(got, part) {
			t.Errorf("Compare didn't say %q; it said:\n%s", part, got)
		}
	}
	if len(problems) != 3 {
		t.Errorf("want 3 problems, got %d:\n%s", len(problems), got)
	}
	if _, err := Compare(want, filepath.Join(dir, "no-such-folder")); err == nil {
		t.Error("a folder that can't be read must be an error, not an empty answer")
	}
}
