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
	problems, err := Compare(files, filepath.Join("..", "..", "..", SourceDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// Compare finds every way the generated folders differ from the generator's output: a file that
// differs, a file that is missing, and a generated-looking file the generator no longer writes.
func TestCompareFindsEveryDifference(t *testing.T) {
	dir := t.TempDir()
	for _, g := range GeneratedDirs {
		if err := os.MkdirAll(filepath.Join(dir, g), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"lib/generated/a.ts": "A\n", "lib/generated/b.ts": "B\n", "test/generated/c.ts": "C\n"}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("lib/generated/a.ts", "A changed\n")
	write("test/generated/c.ts", "C\n")
	write("lib/generated/old.ts", Header+"\n")
	write("test/generated/old2.ts", "anything\n")
	// A test file beside the generated ones is not the generator's and is left alone.
	write("lib/generated/x.test.ts", "test\n")
	problems, err := Compare(want, dir)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(problems)
	got := strings.Join(problems, "\n")
	for _, part := range []string{"lib/generated/a.ts differs", "lib/generated/b.ts is missing", "lib/generated/old.ts is not written",
		"test/generated/old2.ts is not written"} {
		if !strings.Contains(got, part) {
			t.Errorf("Compare didn't say %q; it said:\n%s", part, got)
		}
	}
	if len(problems) != 4 {
		t.Errorf("want 4 problems, got %d:\n%s", len(problems), got)
	}
	if _, err := Compare(want, filepath.Join(dir, "no-such-folder")); err == nil {
		t.Error("a folder that can't be read must be an error, not an empty answer")
	}
}

// Write writes every file, and removes an old generated file it no longer writes (never a test).
func TestWriteRemovesOldFilesButNotTests(t *testing.T) {
	dir := t.TempDir()
	for _, g := range GeneratedDirs {
		if err := os.MkdirAll(filepath.Join(dir, g), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"lib/generated/old.ts", "lib/generated/keep.test.ts"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"lib/generated/a.ts": "A\n", "test/generated/c.ts": "C\n"}
	if err := Write(want, dir); err != nil {
		t.Fatal(err)
	}
	problems, err := Compare(want, dir)
	if err != nil || len(problems) != 0 {
		t.Errorf("after Write: %v %v", problems, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib/generated/old.ts")); !os.IsNotExist(err) {
		t.Errorf("old.ts was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lib/generated/keep.test.ts")); err != nil {
		t.Errorf("the test beside them was removed: %v", err)
	}
}
