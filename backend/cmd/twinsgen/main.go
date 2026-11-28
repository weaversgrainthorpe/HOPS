// Command twinsgen writes the browser's copies of the lists HOPS's server keeps: every list both
// sides need is written once, in Go, and frontend/src/lib/generated/*.ts is generated from it
// (direction item 5c; design §4.8). The generated files are committed, so a clean checkout builds
// with no Go; the twins-generated guard and this package's test fail when they differ from what
// this writes.
//
// It is a build-time tool for developers: it is never part of HOPS's own program (the release
// builds build ./cmd/hops only).
//
//	cd frontend && npm run twins          # (re)write them
//	cd frontend && npm run twins:check    # exit 1 when one is out of date, 2 when it couldn't check
//
// Rules written as code that both sides run (where a folder pushes things aside, a folder's
// minimum, …) are not generated: they are kept as two copies that both pass one shared file of
// cases (decision 16, the named exception to item 5c).
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SourceDir is the browser code's folder, from the repository's root; every generated file's name
// is its path under it.
const SourceDir = "frontend/src"

// GeneratedDirs are the folders under SourceDir that hold only generated files (and tests beside
// them): the app's, and the tests' own (test/: data only tests use, never part of the app).
var GeneratedDirs = []string{"lib/generated", "test/generated"}

func main() {
	check := flag.Bool("check", false, "exit 1 if a generated file is out of date (nothing is written)")
	flag.Parse()
	dir, err := sourceDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "twinsgen: couldn't find the browser code's folder:", err)
		os.Exit(2)
	}
	files, err := Generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, "twinsgen: couldn't generate:", err)
		os.Exit(2)
	}
	if *check {
		problems, err := Compare(files, dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "twinsgen: couldn't check:", err)
			os.Exit(2)
		}
		for _, p := range problems {
			fmt.Println("twins-generated:", p)
		}
		if len(problems) > 0 {
			fmt.Printf("twinsgen: %d of the browser's generated lists are out of date: run `npm run twins` in frontend/ and commit them\n", len(problems))
			os.Exit(1)
		}
		fmt.Printf("twinsgen: the %d generated files under %s are current\n", len(files), SourceDir)
		return
	}
	if err := Write(files, dir); err != nil {
		fmt.Fprintln(os.Stderr, "twinsgen:", err)
		os.Exit(1)
	}
	fmt.Printf("twinsgen: wrote %d files under %s\n", len(files), SourceDir)
}

// sourceDir is SourceDir under the repository that holds the working folder (found by going up to
// backend/go.mod).
func sourceDir() (string, error) {
	d, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "backend", "go.mod")); err == nil {
			return filepath.Join(d, SourceDir), nil
		}
		up := filepath.Dir(d)
		if up == d {
			return "", errors.New("no backend/go.mod above the working folder")
		}
		d = up
	}
}

// isOurs: every file in the folder is the generator's, except tests beside them.
func isOurs(name string) bool {
	return strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".test.ts")
}

// Compare lists every way the generated folders under dir differ from files: a file that differs,
// one that is missing, and one the generator no longer writes. A folder that can't be read is an
// error, never "no problems".
func Compare(files map[string]string, dir string) ([]string, error) {
	var problems []string
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		switch {
		case errors.Is(err, os.ErrNotExist):
			problems = append(problems, n+" is missing")
		case err != nil:
			return nil, err
		case string(got) != files[n]:
			problems = append(problems, n+" differs from what the Go lists make")
		}
	}
	for _, g := range GeneratedDirs {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(g)))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			n := g + "/" + e.Name()
			if _, ok := files[n]; !ok && isOurs(e.Name()) {
				problems = append(problems, n+" is not written by the generator (delete it, or add it to backend/cmd/twinsgen)")
			}
		}
	}
	return problems, nil
}

// Write writes every file and removes any old generated file the generator no longer writes.
func Write(files map[string]string, dir string) error {
	for _, g := range GeneratedDirs {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(g)), 0o755); err != nil {
			return err
		}
	}
	for n, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(n))
		tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
		if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	for _, g := range GeneratedDirs {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(g)))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if _, ok := files[g+"/"+e.Name()]; !ok && isOurs(e.Name()) {
				if err := os.Remove(filepath.Join(dir, filepath.FromSlash(g), e.Name())); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
