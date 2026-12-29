package main

import (
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/licences"
)

const runToFix = "run scripts/build-licences.sh and commit what it changes"

// `hops-helper licences` prints the helper's licence texts and stops, with no settings and no HOPS.
func TestLicencesCommandPrintsTheTexts(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	printed := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		printed <- string(b)
	}()
	so := os.Stdout
	os.Stdout = w
	code := run([]string{"licences"})
	os.Stdout = so
	w.Close()
	out := <-printed
	if code != 0 || out != licences.Text(version) {
		t.Errorf("exit %d, printed %d characters", code, len(out))
	}
	// The heading, HOPS's own licence as it is now, then the software the helper is built from.
	own, err := os.ReadFile("../../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "HOPS helper "+version+": licences\nThe HOPS helper is MIT licensed. ") ||
		!strings.Contains(out, "licence.\n\n"+string(own)+"\n| Software | ") || !strings.Contains(out, "\nLicence texts\n") {
		t.Errorf("it doesn't start with the heading, LICENSE as it is now, then the software: %s. It starts %q", runToFix, out[:min(len(out), 400)])
	}
	if !strings.Contains(usage, "\n  hops-helper licences      print the licences of the software built into the HOPS helper\n") {
		t.Errorf("the usage is:\n%s", usage)
	}
}

// The texts name exactly what the helper is built from (`go list -deps`, which leaves out what only tests use), at its
// version, on every kind of computer it is released for; and what Go wrote into this very program (its build
// information) agrees.
func TestLicencesNameWhatTheHelperIsBuiltFrom(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	golang := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(string(mod))
	if golang == nil {
		t.Fatal("go.mod names no Go version")
	}
	linked := map[string]string{"Go": golang[1]}
	for _, system := range []string{"linux", "darwin", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}", ".")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH=amd64")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", system, err)
		}
		for line := range strings.Lines(string(out)) {
			if name, version, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
				linked[name] = version
			}
		}
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("this program doesn't say what it is built from")
	}
	for _, d := range info.Deps {
		if v, ok := linked[d.Path]; ok && v != d.Version {
			t.Errorf("this program is built from %s %s, and go list says %s", d.Path, d.Version, v)
		}
	}
	named := map[string]string{}
	for _, row := range regexp.MustCompile(`(?m)^\| (\S+) \| (v?\d\S*) \|`).FindAllStringSubmatch(licences.Text(version), -1) {
		named[row[1]] = row[2]
	}
	for name, v := range linked {
		if named[name] != v {
			t.Errorf("the HOPS helper is built from %s %s, and its licence texts give %q: %s", name, v, named[name], runToFix)
		}
	}
	for name := range named {
		if linked[name] == "" {
			t.Errorf("the licence texts name %s, which isn't in the HOPS helper: %s", name, runToFix)
		}
	}
}
