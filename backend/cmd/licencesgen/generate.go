package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// The files Generate makes, from the repository's root.
const (
	noticesFile = "THIRD_PARTY_NOTICES.md"
	hopsFile    = "backend/internal/licences/licences.txt"
	helperFile  = "helper/internal/licences/licences.txt"
)

// The generated part of THIRD_PARTY_NOTICES.md is from startMark to endMark, both included.
const (
	startMark = "<!-- software: start (written by scripts/build-licences.sh; don't change it by hand) -->"
	endMark   = "<!-- software: end -->"
)

// systems are the kinds of computer HOPS and its helper are released for (scripts/build-rc.sh,
// helper/scripts/build-release.sh): some modules are only in the program for one of them. The kind of
// processor changes none of them.
var systems = []string{"linux", "darwin", "windows"}

//go:embed browser_packages.txt
var browserPackages string

// piece is one piece of software: what the notices' table says of it, and its licence files.
type piece struct {
	name, version, licence, copyright string
	files                             []licenceFile
}

type licenceFile struct{ name, text string }

// Generate makes every file, by its path from root. Anything missing stops it with an error that names it, so
// no file is ever written with a hole in it.
func Generate(root string) (map[string]string, error) {
	golang, goroot, err := goItself(filepath.Join(root, "backend"))
	if err != nil {
		return nil, err
	}
	modules, packages, err := linkedModules(filepath.Join(root, "backend"), "./cmd/hops")
	if err != nil {
		return nil, err
	}
	browser, err := browserPieces(filepath.Join(root, "frontend"))
	if err != nil {
		return nil, err
	}
	helperGo, _, err := goItself(filepath.Join(root, "helper"))
	if err != nil {
		return nil, err
	}
	helperModules, _, err := linkedModules(filepath.Join(root, "helper"), "./cmd/hops-helper")
	if err != nil {
		return nil, err
	}
	hops := slices.Concat([]piece{golang}, modules, browser)
	helper := append([]piece{helperGo}, helperModules...)
	apache, err := apacheText(goroot)
	if err != nil {
		return nil, err
	}

	section := softwareSection(hops, helper, slices.Contains(packages, "golang.org/x/net/publicsuffix"))
	old, err := os.ReadFile(filepath.Join(root, noticesFile)) // #nosec G304 -- the repository's own file
	if err != nil {
		return nil, err
	}
	notices, err := putSection(string(old), section)
	if err != nil {
		return nil, err
	}

	own, err := os.ReadFile(filepath.Join(root, "LICENSE")) // #nosec G304 -- the repository's own file
	if err != nil {
		return nil, fmt.Errorf("HOPS's own licence: %w", err)
	}
	if !strings.Contains(string(own), "Permission is hereby granted, free of charge") {
		return nil, errors.New("HOPS's own LICENSE isn't the MIT License, which the texts say it is")
	}

	copied, err := publishedTexts(filepath.Join(root, "backend", "cmd", "licencesgen", "published"))
	if err != nil {
		return nil, err
	}

	// Apache License 2.0 asks that a copy of the licence goes with the work: the icon sets under it, and each
	// piece whose own file only names it.
	under := []string{"Material Design Icons", "Dashboard Icons"}
	for _, p := range hops {
		if strings.Contains(p.licence, apacheName) {
			under = append(under, p.name+" "+p.version)
		}
	}
	return map[string]string{
		noticesFile: notices,
		hopsFile: "HOPS is MIT licensed. It includes the third-party software, icons, photos and data listed below, each under\n" +
			"its own licence.\n\n" + string(own) + "\n" + notices + "\n" + textsSection(slices.Concat(hops, helper), copied, under, apache),
		helperFile: "The HOPS helper is MIT licensed. It includes the third-party software listed below, each under its own\n" +
			"licence.\n\n" + string(own) + "\n" + table(helper) + "\n" + textsSection(helper, nil, nil, ""),
	}, nil
}

// goItself is Go (its standard library is in every program), and the folder it is in. The version is the one
// dir's go.mod names, which the release builds use; another one's licences would be the wrong ones.
func goItself(dir string) (piece, string, error) {
	out, err := goCommand(dir, "", "env", "GOROOT", "GOVERSION")
	if err != nil {
		return piece{}, "", err
	}
	goroot, version, _ := strings.Cut(strings.TrimSpace(out), "\n")
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod")) // #nosec G304 -- the repository's own file
	if err != nil {
		return piece{}, "", err
	}
	want := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(string(mod))
	if want == nil || version != "go"+want[1] {
		return piece{}, "", fmt.Errorf("this is %s, and %s/go.mod asks for another: run it with that one", version, filepath.Base(dir))
	}
	p, err := newPiece("Go", want[1], goroot)
	return p, goroot, err
}

// linkedModules are the modules whose packages are in the program pkg (in the module at dir) on any of the
// systems, sorted, and every package in it. go.mod's own list also has what only tests or other systems use.
func linkedModules(dir, pkg string) ([]piece, []string, error) {
	found := map[string]piece{}
	packages := map[string]bool{}
	for _, system := range systems {
		out, err := goCommand(dir, system, "list", "-deps",
			"-f", "{{.ImportPath}}\t{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", pkg)
		if err != nil {
			return nil, nil, err
		}
		for line := range strings.Lines(out) {
			f := strings.Split(strings.TrimSpace(line), "\t")
			packages[f[0]] = true
			if len(f) == 1 { // Go's own, or this repository's
				continue
			}
			if len(f) != 4 {
				return nil, nil, fmt.Errorf("%s: its folder isn't on this computer: run go mod download in %s", f[1], dir)
			}
			if _, ok := found[f[1]]; ok {
				continue
			}
			p, err := newPiece(f[1], f[2], f[3])
			if err != nil {
				return nil, nil, err
			}
			found[f[1]] = p
		}
	}
	var out []piece
	for _, p := range found {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	var names []string
	for p := range packages {
		names = append(names, p)
	}
	return out, names, nil
}

// goCommand is what `go args` prints in dir, for system ("" is this one).
func goCommand(dir, system string, args ...string) (string, error) {
	cmd := exec.Command("go", args...) // #nosec G204 -- the generator's own words
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if system != "" {
		cmd.Env = append(cmd.Env, "GOOS="+system, "GOARCH=amd64")
	}
	out, err := cmd.Output()
	if err != nil {
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			err = errors.New(strings.TrimSpace(string(failed.Stderr)))
		}
		return "", fmt.Errorf("go %s in %s: %w", args[0], dir, err)
	}
	return string(out), nil
}

// listedPackages are browser_packages.txt's packages, each by its folder in node_modules.
func listedPackages(list string) []string {
	var out []string
	for line := range strings.Lines(list) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// packageName is the name of the package in that folder of node_modules: "a/node_modules/b" is a's own copy of b.
func packageName(folder string) string {
	_, name, found := strings.Cut(folder, "/node_modules/")
	if !found {
		return folder
	}
	return packageName(name)
}

// browserPieces are the packages of browser_packages.txt: versions from package-lock.json, licences from
// node_modules, which must hold that same version.
func browserPieces(frontend string) ([]piece, error) {
	raw, err := os.ReadFile(filepath.Join(frontend, "package-lock.json")) // #nosec G304 -- the repository's own file
	if err != nil {
		return nil, err
	}
	type versioned struct {
		Version string `json:"version"`
	}
	var lock struct {
		Packages map[string]versioned `json:"packages"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		return nil, fmt.Errorf("package-lock.json: %w", err)
	}
	var out []piece
	for _, folder := range listedPackages(browserPackages) {
		name, version := packageName(folder), lock.Packages["node_modules/"+folder].Version
		if version == "" {
			return nil, fmt.Errorf("%s: it is in browser_packages.txt but not in package-lock.json", name)
		}
		dir := filepath.Join(frontend, "node_modules", filepath.FromSlash(folder))
		var installed versioned
		raw, err := os.ReadFile(filepath.Join(dir, "package.json")) // #nosec G304 -- a listed package's own file
		if err == nil {
			err = json.Unmarshal(raw, &installed)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: it isn't installed: run npm ci in frontend: %w", name, err)
		}
		if installed.Version != version {
			return nil, fmt.Errorf("%s: %s is installed and package-lock.json says %s: run npm ci in frontend", name, installed.Version, version)
		}
		p, err := newPiece(name, version, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
