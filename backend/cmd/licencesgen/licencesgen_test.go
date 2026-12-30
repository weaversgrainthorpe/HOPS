package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// tables reads the 2 software tables of THIRD_PARTY_NOTICES.md: version by name, for HOPS and for its helper.
func tables(t *testing.T) (hops, helper map[string]string) {
	t.Helper()
	raw, err := os.ReadFile("../../../" + noticesFile)
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(raw), startMark)
	section, _, _ = strings.Cut(section, endMark)
	first, second, ok := strings.Cut(section, "\nIn the HOPS helper:\n")
	if !ok {
		t.Fatal("the software section has no table for the HOPS helper")
	}
	read := func(part string) map[string]string {
		out := map[string]string{}
		for _, row := range regexp.MustCompile(`(?m)^\| (\S+) \| (v?\d\S*) \|`).FindAllStringSubmatch(part, -1) {
			out[row[1]] = row[2]
		}
		return out
	}
	return read(first), read(second)
}

// The notices name exactly the software the programs are built from, at its version, on every kind of computer HOPS is
// released for: `go list -deps` of each program, which leaves out what only tests use and what go.mod only mentions.
// The browser's packages are checked against package-lock.json by the browser's own test (softwareNotices.test.ts).
func TestTheNoticesFollowTheSoftware(t *testing.T) {
	const run = "run scripts/build-licences.sh and commit what it changes"
	hops, helper := tables(t)
	for _, folder := range listedPackages(browserPackages) {
		name := packageName(folder)
		if hops[name] == "" {
			t.Errorf("%s is in browser_packages.txt and not in %s: %s", name, noticesFile, run)
		}
		delete(hops, name)
	}
	for _, c := range []struct {
		dir, pkg string
		named    map[string]string
	}{{"../..", "./cmd/hops", hops}, {"../../../helper", "./cmd/hops-helper", helper}} {
		mod, err := os.ReadFile(filepath.Join(c.dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		golang := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(string(mod))
		if golang == nil {
			t.Fatalf("%s/go.mod names no Go version", c.dir)
		}
		modules, _, err := linkedModules(c.dir, c.pkg)
		if err != nil {
			t.Fatal(err)
		}
		linked := map[string]string{"Go": golang[1]}
		for _, m := range modules {
			linked[m.name] = m.version
		}
		if len(linked) < 2 {
			t.Fatalf("%s: no module found", c.pkg)
		}
		for _, name := range slices.Sorted(maps.Keys(linked)) {
			if c.named[name] != linked[name] {
				t.Errorf("%s is built from %s %s, and %s gives %q: %s", c.pkg, name, linked[name], noticesFile, c.named[name], run)
			}
		}
		for name := range c.named {
			if linked[name] == "" {
				t.Errorf("%s names %s, which isn't in %s: %s", noticesFile, name, c.pkg, run)
			}
		}
	}
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const mit = "MIT License\n\nCopyright (c) 2020 Ann Example\n\nPermission is hereby granted, free of charge, to any person\n"

// Whatever is missing or not understood stops the generator, by the piece's name, so it never writes a file with a hole in it.
func TestAMissingLicenceStopsIt(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		says  string
	}{
		{"none", map[string]string{"README.md": "hello"}, "example.com/x: no licence file found in <dir>"},
		{"empty", map[string]string{"LICENSE": "\n"}, "example.com/x: <dir>/LICENSE is empty, or isn't plain text"},
		{"unknown", map[string]string{"LICENSE": "Copyright 2020 Ann Example\nAsk me first."}, "example.com/x: HOPS doesn't know the licence in <dir>/LICENSE"},
		{"no copyright", map[string]string{"LICENSE": "Permission is hereby granted, free of charge"}, "example.com/x: no copyright line in <dir>/LICENSE"},
		{"not its own", map[string]string{"LICENSE-OTHER": mit}, "example.com/x: none of its licence files in <dir> is its own"},
	} {
		dir := writeFiles(t, c.files)
		_, err := newPiece("example.com/x", "v1.0.0", dir)
		if err == nil || !strings.HasPrefix(filepath.ToSlash(err.Error()), strings.ReplaceAll(c.says, "<dir>", filepath.ToSlash(dir))) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := newPiece("example.com/x", "v1.0.0", filepath.Join(t.TempDir(), "gone")); err == nil || !strings.HasPrefix(err.Error(), "example.com/x: couldn't read its folder: ") {
		t.Errorf("a folder that isn't there: %v", err)
	}

	// A browser package that isn't in the lock, isn't installed, or is installed at another version.
	first := listedPackages(browserPackages)[0]
	lock := `{"packages":{"node_modules/` + first + `":{"version":"2.0.0"}}}`
	for _, c := range []struct {
		files map[string]string
		says  string
	}{
		{map[string]string{"package-lock.json": `{}`}, first + ": it is in browser_packages.txt but not in package-lock.json"},
		{map[string]string{"package-lock.json": lock}, first + ": it isn't installed: run npm ci in frontend"},
		{map[string]string{"package-lock.json": lock, "node_modules/" + first + "/package.json": `{"version":"1.0.0"}`, "node_modules/" + first + "/LICENSE": mit},
			first + ": 1.0.0 is installed and package-lock.json says 2.0.0"},
	} {
		if _, err := browserPieces(writeFiles(t, c.files)); err == nil || !strings.HasPrefix(err.Error(), c.says) {
			t.Errorf("want %q, got %v", c.says, err)
		}
	}

	// The first part of rolldown's second licence file is all HOPS carries: without the line it ends at, nobody knows how much.
	if _, err := newPiece("rolldown", "1.0.0", writeFiles(t, map[string]string{"LICENSE": mit, "THIRD-PARTY-LICENSE": mit})); err == nil || !strings.Contains(err.Error(), "see onlyUpTo") {
		t.Errorf("rolldown's second licence file without its line: %v", err)
	}

	if _, err := putSection("# Third-party notices\n", "new"); err == nil {
		t.Error("notices with no software marks were taken")
	}
	if _, err := apacheText(t.TempDir()); err == nil {
		t.Error("a missing Apache License 2.0 was taken")
	}
}

// npm keeps 2 copies of devalue: the piece is the one in the listed folder, with its version and its licence, under
// the package's own name.
func TestTheListedCopyOfABrowserPackage(t *testing.T) {
	const own, other = "@sveltejs/kit/node_modules/devalue", "devalue"
	if !slices.Contains(listedPackages(browserPackages), own) {
		t.Fatalf("browser_packages.txt has no %s", own)
	}
	files := map[string]string{}
	var lock []string
	for _, folder := range listedPackages(browserPackages) {
		files["node_modules/"+folder+"/package.json"] = `{"version":"1.0.0"}`
		files["node_modules/"+folder+"/LICENSE"] = mit
		files["node_modules/"+folder+"/LICENSE.md"] = mit + "\n# Licenses of bundled dependencies\n"
		lock = append(lock, `"node_modules/`+folder+`":{"version":"1.0.0"}`)
	}
	files["node_modules/"+other+"/package.json"] = `{"version":"0.9.0"}`
	files["node_modules/"+other+"/LICENSE"] = strings.ReplaceAll(mit, "Ann", "Wrong")
	files["package-lock.json"] = `{"packages":{"node_modules/` + other + `":{"version":"0.9.0"},` + strings.Join(lock, ",") + `}}`
	pieces, err := browserPieces(writeFiles(t, files))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(pieces, func(p piece) bool { return p.name == "devalue" })
	if i < 0 || pieces[i].version != "1.0.0" || pieces[i].copyright != "Copyright (c) 2020 Ann Example" {
		t.Errorf("devalue isn't the listed copy: %+v", pieces)
	}
}

// A piece's row comes from its own licence file, every licence file's text is kept whole, and a text 2 pieces share word
// for word is there once, under both names.
func TestAPieceAndItsTexts(t *testing.T) {
	dir := writeFiles(t, map[string]string{"LICENSE.md": mit, "NOTICE": "Copyright 2011 Bob\r\nLicensed under the Apache License, Version 2.0\r\n", "license.go": "package x"})
	a, err := newPiece("example.com/a", "v1.0.0", dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.licence != "MIT License, Apache License 2.0" || a.copyright != "Copyright (c) 2020 Ann Example" || len(a.files) != 2 {
		t.Errorf("%+v", a)
	}
	b, err := newPiece("example.com/b", "v2.0.0", writeFiles(t, map[string]string{"LICENSE": mit}))
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("=", 78)
	want := "Licence texts\n\n" + line + "\nexample.com/a v1.0.0 (LICENSE.md)\nexample.com/b v2.0.0\n" + line + "\n\n" + mit +
		"\n" + line + "\nexample.com/a v1.0.0 (NOTICE)\n" + line + "\n\nCopyright 2011 Bob\nLicensed under the Apache License, Version 2.0\n"
	if got := textsSection([]piece{a, b}, nil, nil, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := copyrights("Copyright (C) 2008\n  Wyatt Example\n  All rights reserved\n"); !slices.Equal(got, []string{"Copyright (C) 2008 Wyatt Example"}) {
		t.Errorf("a name on the next line: %q", got)
	}
}

// The licence files kept in published are the ones their projects publish: each is as its checksum in SOURCES.txt says, and
// the generator stops for one that was edited, isn't there, or isn't listed.
func TestThePublishedLicencesAreAsPublished(t *testing.T) {
	texts, err := publishedTexts("published")
	if err != nil {
		t.Fatal(err)
	}
	if len(texts) != 2 || texts[0].name != "Heimdall-Apps" || texts[1].name != "Font Awesome Free 6.7.2" {
		t.Errorf("%d texts", len(texts))
	}
	const hello = "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03" // of "hello\n"
	list := "# a comment\nA Project\ta/LICENSE\t" + hello + "\thttps://example.com/LICENSE\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		says  string
	}{
		{"as published", map[string]string{"SOURCES.txt": list, "a/LICENSE": "hello\n"}, ""},
		{"edited", map[string]string{"SOURCES.txt": list, "a/LICENSE": "hullo\n"}, "A Project: a/LICENSE isn't as published"},
		{"not there", map[string]string{"SOURCES.txt": list}, "A Project: "},
		{"not listed", map[string]string{"SOURCES.txt": list, "a/LICENSE": "hello\n", "b/LICENSE": "x"}, "b/LICENSE isn't in SOURCES.txt"},
		{"no list", map[string]string{"SOURCES.txt": "# nothing\n"}, "SOURCES.txt lists no licence file"},
	} {
		got, err := publishedTexts(writeFiles(t, c.files))
		if c.says == "" {
			if err != nil || len(got) != 1 || got[0].text != "hello\n" {
				t.Errorf("%s: %v, %v", c.name, got, err)
			}
		} else if err == nil || !strings.HasPrefix(err.Error(), c.says) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
