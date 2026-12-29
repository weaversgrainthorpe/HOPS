// Command licencesgen writes HOPS's list of the software it is built from, and the licence texts every copy
// of HOPS carries (Ruling R18, R28: made from Go's and npm's own records, never typed). The files are
// committed, so a clean checkout builds without it:
//
//   - THIRD_PARTY_NOTICES.md, the section between its two software marks;
//   - backend/internal/licences/licences.txt, built into hops;
//   - helper/internal/licences/licences.txt, built into hops-helper.
//
// It is a build-time tool for developers: it is never part of HOPS's own program (the release builds build
// ./cmd/hops only). It needs no network: the modules are in Go's module cache, and the browser packages in
// frontend/node_modules.
//
//	scripts/build-licences.sh            # (re)write them
//	scripts/build-licences.sh --check    # write nothing: say which is out of date, and fail
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

func main() {
	check := flag.Bool("check", false, "exit 1 if a file is out of date (nothing is written)")
	flag.Parse()
	root, err := repoRoot()
	if err != nil {
		stop(err)
	}
	files, err := Generate(root)
	if err != nil {
		stop(err)
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	stale := 0
	for _, n := range names {
		path := filepath.Join(root, filepath.FromSlash(n))
		if *check {
			got, err := os.ReadFile(path) // #nosec G304 -- one of Generate's own names
			if err != nil {
				stop(err)
			}
			if string(got) != files[n] {
				stale++
				fmt.Printf("licencesgen: %s is out of date: run scripts/build-licences.sh and commit it\n", n)
			}
			continue
		}
		if err := os.WriteFile(path, []byte(files[n]), 0o644); err != nil { // #nosec G306 -- source files
			stop(err)
		}
		fmt.Printf("licencesgen: wrote %s (%d bytes)\n", n, len(files[n]))
	}
	if stale > 0 {
		os.Exit(1)
	}
	if *check {
		fmt.Printf("licencesgen: the %d files are current\n", len(files))
	}
}

func stop(err error) {
	fmt.Fprintln(os.Stderr, "licencesgen:", err)
	os.Exit(2)
}

// repoRoot is the repository that holds the working folder (found by going up to backend/go.mod).
func repoRoot() (string, error) {
	d, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "backend", "go.mod")); err == nil {
			return d, nil
		}
		up := filepath.Dir(d)
		if up == d {
			return "", errors.New("no backend/go.mod above the working folder")
		}
		d = up
	}
}
