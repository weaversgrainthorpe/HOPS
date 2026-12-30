package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"
)

const (
	apacheName = "Apache License 2.0"
	bsd3Name   = "BSD 3-Clause License"
)

var (
	licenceFileName = regexp.MustCompile(`(?i)(licen[cs]e|copying|notice)`)
	copyrightLine   = regexp.MustCompile(`^[\s#*]*(Copyright\s.*(\([cC]\)|©|\d{4}).*)$`)
	onlyAYear       = regexp.MustCompile(`(?i)^copyright (\(c\)|©)? ?[\d, -]+$`)
)

// noLicenceNamed are the licence files that name no licence, each with the reason that is right.
var noLicenceNamed = map[string]string{
	"modernc.org/memory/LICENSE-LOGO": "the address of the project's logo, which isn't in HOPS",
}

// onlyUpTo are the licence files of which HOPS carries the first part, up to a line of the file.
var onlyUpTo = map[string]string{
	// The rest is the licences of what Vite itself is built with; only Vite's own loader is in HOPS's pages.
	"vite/LICENSE.md": "\n# Licenses of bundled dependencies\n",
	// Rolldown's LICENSE says this file has the licences of the software parts of it are derived from: Rollup's and
	// esbuild's come first and are kept. The rest is for parts of the bundler that never reach HOPS's pages.
	"rolldown/THIRD-PARTY-LICENSE": "\n---\n\nThe following MIT license applies to @emnapi/core",
}

// newPiece reads a piece's licence files, at the top of its folder.
func newPiece(name, version, dir string) (piece, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return piece{}, fmt.Errorf("%s: couldn't read its folder: %w", name, err)
	}
	p := piece{name: name, version: version}
	var licences []string
	for _, e := range entries {
		if e.IsDir() || !licenceFileName.MatchString(e.Name()) || filepath.Ext(e.Name()) == ".go" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name())) // #nosec G304 -- a licence file of a listed piece
		if err != nil {
			return piece{}, fmt.Errorf("%s: %w", name, err)
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		id := name + "/" + e.Name()
		if end, ok := onlyUpTo[id]; ok {
			var found bool
			if text, _, found = strings.Cut(text, end); !found {
				return piece{}, fmt.Errorf("%s: %s has no line %q any more: see onlyUpTo", name, e.Name(), strings.TrimSpace(end))
			}
		}
		text = strings.Trim(text, "\n")
		if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
			return piece{}, fmt.Errorf("%s: %s is empty, or isn't plain text", name, filepath.Join(dir, e.Name()))
		}
		named := licenceNames(text)
		if len(named) == 0 && noLicenceNamed[id] == "" {
			return piece{}, fmt.Errorf("%s: HOPS doesn't know the licence in %s: add it to licenceNames", name, filepath.Join(dir, e.Name()))
		}
		p.files = append(p.files, licenceFile{e.Name(), text})
		for _, l := range named {
			if !slices.Contains(licences, l) {
				licences = append(licences, l)
			}
		}
	}
	if len(p.files) == 0 {
		return piece{}, fmt.Errorf("%s: no licence file found in %s", name, dir)
	}
	// The piece's own licence file is the one named just LICENSE (or LICENSE.md …): its copyright is the piece's.
	own := slices.IndexFunc(p.files, func(f licenceFile) bool {
		stem, _, _ := strings.Cut(strings.ToLower(f.name), ".")
		return stem == "license" || stem == "licence" || stem == "copying"
	})
	if own < 0 {
		return piece{}, fmt.Errorf("%s: none of its licence files in %s is its own (LICENSE)", name, dir)
	}
	p.copyright = strings.Join(copyrights(p.files[own].text), "; ")
	if p.copyright == "" {
		return piece{}, fmt.Errorf("%s: no copyright line in %s", name, filepath.Join(dir, p.files[own].name))
	}
	p.licence = strings.Join(licences, ", ")
	return p, nil
}

// licenceNames are the licences a licence file's text gives, by their own words.
func licenceNames(text string) []string {
	flat := strings.Join(strings.Fields(text), " ")
	has := func(words string) bool { return strings.Contains(flat, words) }
	var out []string
	if has("Redistribution and use in source and binary forms") {
		if !has("Neither the name") {
			return nil // a BSD licence of another kind: none of HOPS's pieces has one, so it isn't guessed
		}
		out = append(out, bsd3Name)
	}
	if has("Permission is hereby granted, free of charge") || has("Licensed under the MIT license") {
		out = append(out, "MIT License")
	}
	if has("Licensed under the Apache License, Version 2.0") {
		out = append(out, apacheName)
	}
	if has("has been dedicated to the public domain by the authors") {
		out = append(out, "public domain")
	}
	return out
}

// copyrights are the copyright lines of a licence file; a line with only a year has the name on the next.
func copyrights(text string) []string {
	var out []string
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		m := copyrightLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		c := strings.TrimSpace(m[1])
		if onlyAYear.MatchString(c) && i+1 < len(lines) {
			c += " " + strings.TrimSpace(lines[i+1])
		}
		out = append(out, c)
	}
	return out
}

// apacheText is the whole Apache License 2.0, from the copy that comes with Go.
func apacheText(goroot string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(goroot, "src/cmd/vendor/github.com/google/pprof/LICENSE")) // #nosec G304 -- Go's own file
	if err != nil {
		return "", fmt.Errorf("%s: the copy that comes with Go: %w", apacheName, err)
	}
	text := strings.Trim(string(raw), "\n")
	for _, part := range []string{"Version 2.0, January 2004", "TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION",
		"9. Accepting Warranty or Additional Liability.", "END OF TERMS AND CONDITIONS"} {
		if !strings.Contains(text, part) {
			return "", fmt.Errorf("%s: the copy that comes with Go isn't whole: it has no %q", apacheName, part)
		}
	}
	return text, nil
}

func table(pieces []piece) string {
	var b strings.Builder
	b.WriteString("| Software | Version | Licence | Copyright |\n|----------|---------|---------|-----------|\n")
	for _, p := range pieces {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", p.name, p.version, p.licence, strings.ReplaceAll(p.copyright, "|", `\|`))
	}
	return b.String()
}

// softwareSection is the generated part of THIRD_PARTY_NOTICES.md.
func softwareSection(hops, helper []piece, suffixList bool) string {
	var b strings.Builder
	b.WriteString(startMark + `
## Software built into HOPS

HOPS and the HOPS helper are built from the open-source software below. A few
pieces are only in HOPS for some systems (Linux, macOS or Windows). Each piece's
own licence text is in the licence texts HOPS carries: the Dashboard Icons
paragraph, under the icon sets below, says where to find them.

In HOPS:

`)
	b.WriteString(table(hops))
	if suffixList {
		fmt.Fprintf(&b, `
golang.org/x/net carries the **Public Suffix List** (<https://publicsuffix.org/>),
which is under the Mozilla Public License 2.0
(<https://www.mozilla.org/MPL/2.0/>). HOPS uses it unchanged. The copy in HOPS is
%s.
`, publicsuffix.List.String())
	}
	b.WriteString("\nIn the HOPS helper:\n\n")
	b.WriteString(table(helper))
	b.WriteString(endMark)
	return b.String()
}

// putSection is notices with the part between the two marks made new.
func putSection(notices, section string) (string, error) {
	before, rest, ok := strings.Cut(notices, startMark)
	_, after, ended := strings.Cut(rest, endMark)
	if !ok || !ended {
		return "", errors.New(noticesFile + ": its two software marks aren't there, so there is nowhere to write the list")
	}
	return before + section + after, nil
}

// publishedTexts are the licence files kept in dir, by their projects' names, in the order of its SOURCES.txt. Each must be
// as its checksum there says, and every file in dir must be listed.
func publishedTexts(dir string) ([]licenceFile, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "SOURCES.txt")) // #nosec G304 -- the generator's own list
	if err != nil {
		return nil, err
	}
	var out []licenceFile
	listed := map[string]bool{"SOURCES.txt": true}
	for line := range strings.Lines(string(raw)) {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("SOURCES.txt: %q doesn't have 4 parts", line)
		}
		text, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f[1]))) // #nosec G304 -- a file its list names
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f[0], err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(text)) != f[2] {
			return nil, fmt.Errorf("%s: %s isn't as published: its SHA-256 isn't the one in SOURCES.txt", f[0], f[1])
		}
		listed[f[1]] = true
		out = append(out, licenceFile{f[0], string(text)})
	}
	if len(out) == 0 {
		return nil, errors.New("SOURCES.txt lists no licence file")
	}
	return out, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err == nil && !listed[filepath.ToSlash(name)] {
			err = fmt.Errorf("%s isn't in SOURCES.txt", filepath.ToSlash(name))
		}
		return err
	})
}

// textsSection is each licence file's text, whole, under the pieces it is for, then the published ones. A text that
// several pieces have word for word is there once, under all their names.
func textsSection(pieces []piece, published []licenceFile, apacheFor []string, apache string) string {
	type group struct {
		names []string
		text  string
	}
	var groups []*group
	add := func(name, text string) {
		i := slices.IndexFunc(groups, func(g *group) bool { return g.text == text })
		if i < 0 {
			i = len(groups)
			groups = append(groups, &group{text: text})
		}
		if !slices.Contains(groups[i].names, name) {
			groups[i].names = append(groups[i].names, name)
		}
	}
	for _, p := range pieces {
		for _, f := range p.files {
			name := p.name + " " + p.version
			if len(p.files) > 1 {
				name += " (" + f.name + ")"
			}
			add(name, f.text)
		}
	}
	for _, f := range published {
		add(f.name, strings.TrimSuffix(f.text, "\n")) // the line's end is put back below
	}
	if apache != "" {
		for _, name := range apacheFor {
			add(name+" ("+apacheName+")", apache)
		}
	}
	line := strings.Repeat("=", 78)
	var b strings.Builder
	b.WriteString("Licence texts\n")
	for _, g := range groups {
		fmt.Fprintf(&b, "\n%s\n%s\n%s\n\n%s\n", line, strings.Join(g.names, "\n"), line, g.text)
	}
	return b.String()
}
