package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/licences"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// `hops licences` prints the texts and stops, whatever the data folder is: it opens and makes nothing.
func TestLicencesCommandPrintsTheTexts(t *testing.T) {
	print, ok := subcommands["licences"]
	if !ok {
		t.Fatal("there is no licences command")
	}
	data := filepath.Join(t.TempDir(), "data")
	var out, said strings.Builder
	if code := print(data, nil, &out, &said); code != 0 || out.String() != licences.Text(version.String()) || said.Len() != 0 {
		t.Errorf("exit %d, %d characters, said %q", code, out.Len(), said.String())
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Errorf("it touched the data folder: %v", err)
	}
	if !strings.Contains(usageText(), "  hops licences                   print the licences of the software, icons and photos built into HOPS\n") {
		t.Errorf("the usage is:\n%s", usageText())
	}

	// Cut short (a full disk, for example), it says so and fails.
	said.Reset()
	if code := print(data, nil, fullDisk{}, &said); code != 1 || said.String() != "Couldn't print all of the licences: no space left\n" {
		t.Errorf("exit %d, said %q", code, said.String())
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left") }

var _ io.Writer = fullDisk{}

// The text names each module this very program is built from, at its version: what Go wrote into it (its build
// information), less what only its tests use (`go list -deps` leaves that out). licencesgen's own test does the same
// for every kind of computer, both ways.
func TestLicencesNameWhatThisProgramIsBuiltFrom(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	if !ok || len(info.Deps) == 0 {
		t.Fatal("this program doesn't say what it is built from")
	}
	list, err := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}{{end}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	text, checked := licences.Text(version.String()), 0
	for _, d := range info.Deps {
		if !strings.Contains(string(list), d.Path+"\n") {
			continue
		}
		checked++
		if !strings.Contains(text, "\n| "+d.Path+" | "+d.Version+" | ") {
			t.Errorf("HOPS is built from %s %s, and its licence texts don't say so: run scripts/build-licences.sh and commit what it changes", d.Path, d.Version)
		}
	}
	if checked == 0 {
		t.Error("no module was checked")
	}
}
