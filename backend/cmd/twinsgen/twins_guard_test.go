package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGuardTwinsGenerated is the twins-generated guard (scripts/lib/tenet_guards.py runs it): the
// browser's generated lists are exactly what the Go lists make (direction item 5c, design §4.8).
// It first proves it can fail (GUARD-CANARY ok): over a planted copy, a changed file, a missing
// file and a left-over file are each caught, and an exact copy passes. Then each difference in the
// real tree is a `twins-generated:` line.
func TestGuardTwinsGenerated(t *testing.T) {
	files, err := Generate()
	if err != nil {
		t.Fatalf("couldn't generate: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("the generator makes no files, so there is nothing to compare")
	}
	if err := guardCanaries(t, files); err != nil {
		t.Fatalf("canary: %v", err)
	}
	fmt.Println("GUARD-CANARY ok")
	src := filepath.Join("..", "..", "..", SourceDir)
	problems, err := Compare(files, src)
	if err != nil {
		t.Fatalf("couldn't read the generated files: %v", err)
	}
	fmt.Printf("GUARD-COVERAGE %d generated files under %s (%s) compared with what the Go lists make\n",
		len(files), SourceDir, strings.Join(GeneratedDirs, ", "))
	for _, p := range problems {
		fmt.Println("twins-generated:", p)
	}
	if len(problems) > 0 {
		t.Errorf("%d of the browser's generated lists differ from the Go lists: run `npm run twins` in frontend/", len(problems))
	}
}

// guardCanaries plants copies of the generated files and checks each breach is caught.
func guardCanaries(t *testing.T, files map[string]string) error {
	var first string
	for n := range files {
		if first == "" || n < first {
			first = n
		}
	}
	plant := func(change func(dir string) error) (string, error) {
		dir := t.TempDir()
		if err := Write(files, dir); err != nil {
			return "", err
		}
		if change != nil {
			if err := change(dir); err != nil {
				return "", err
			}
		}
		return dir, nil
	}
	clean, err := plant(nil)
	if err != nil {
		return err
	}
	if p, err := Compare(files, clean); err != nil || len(p) != 0 {
		return fmt.Errorf("an exact copy was flagged: %v %v", p, err)
	}
	for _, c := range []struct {
		why    string
		change func(dir string) error
		want   string
	}{
		{"a changed value", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, filepath.FromSlash(first)), []byte(files[first]+"export const X = 1;\n"), 0o644)
		}, "differs"},
		{"a missing file", func(dir string) error { return os.Remove(filepath.Join(dir, filepath.FromSlash(first))) }, "is missing"},
		{"a left-over file", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, filepath.FromSlash(GeneratedDirs[0]), "gone.ts"), []byte(Header+"\n"), 0o644)
		}, "is not written by the generator"},
	} {
		dir, err := plant(c.change)
		if err != nil {
			return err
		}
		p, err := Compare(files, dir)
		if err != nil {
			return err
		}
		if len(p) != 1 || !strings.Contains(p[0], c.want) {
			return fmt.Errorf("missed %s: %v", c.why, p)
		}
	}
	return nil
}
