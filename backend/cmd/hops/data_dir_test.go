package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

func TestV2DataElsewhere(t *testing.T) {
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	// HOPS 2's usual layout: the program in backend/, started from backend/, data in ../data.
	backend := filepath.Join(root, "HOPS", "backend")
	prog := filepath.Join(backend, "hops")
	v2data := filepath.Join(root, "HOPS", "data")
	for _, d := range []string{backend, v2data} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(prog, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	def := filepath.Join(backend, "data")

	if got := v2DataElsewhere(def, backend, prog); got != "" {
		t.Errorf("no database anywhere: got %q, want none", got)
	}
	if err := os.WriteFile(filepath.Join(v2data, "hops.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := v2DataElsewhere(def, backend, prog); got != v2data {
		t.Errorf("v2 data at ../data from the start folder: got %q, want %q", got, v2data)
	}
	// Started from elsewhere: ../data beside the program still finds it.
	if got := v2DataElsewhere(def, root, prog); got != v2data {
		t.Errorf("v2 data at ../data beside the program: got %q, want %q", got, v2data)
	}
	// The default folder already has a database: that one is used, nothing is flagged.
	if err := os.MkdirAll(def, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(def, "hops.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := v2DataElsewhere(def, backend, prog); got != "" {
		t.Errorf("default folder has a database: got %q, want none", got)
	}
	// A folder called hops.db is not a database.
	other := filepath.Join(root, "x", "backend")
	if err := os.MkdirAll(filepath.Join(root, "x", "data", "hops.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := v2DataElsewhere(filepath.Join(other, "data"), other, filepath.Join(other, "hops")); got != "" {
		t.Errorf("a directory named hops.db: got %q, want none", got)
	}
}

func TestCheckDataDirArg(t *testing.T) {
	cases := []struct {
		name, path, goos string
		want             string // "" = accepted; else a substring of the error
	}{
		{"trailing quote windows", `\\fileserver\share\HOPS Data"`, "windows", "ends in a quote mark"},
		{"trailing quote linux", `/srv/HOPS Data"`, "linux", "ends in a quote mark"},
		{"quote in middle windows", `C:\HOP"S\data`, "windows", `can't contain`},
		{"quote in middle linux", `/srv/HOP"S`, "linux", ""},
		{"UNC path", `\\fileserver\share\HOPS Data`, "windows", ""},
		{"path with spaces", `C:\HOPS Data`, "windows", ""},
		{"trailing backslash no quote", `C:\HOPS Data\`, "windows", ""},
		{"empty", ``, "windows", ""},
	}
	for _, c := range cases {
		err := checkDataDirArgOS(c.path, c.goos)
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", c.name, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestResetPasswordRefusesTrailingQuote(t *testing.T) {
	var out, errb strings.Builder
	code := resetPassword("", []string{"--data", `/srv/HOPS Data"`}, &out, &errb, hopsfind.Search{}, accountOps{})
	if code == 0 || !strings.Contains(errb.String(), "ends in a quote mark") {
		t.Fatalf("code %d, stderr %q", code, errb.String())
	}
}

// HOPS 2 data in its old place: how to have HOPS use it. Only a service somebody made by hand is ever started without --data
// (`hops install` always gives it), and each system keeps what such a service starts in a place of its own.
func TestStartOnHOPS2Data_OnEachSystem(t *testing.T) {
	for goos, c := range map[string]struct{ data, want string }{
		"linux":   {"/srv/data", "start it with --data /srv/data (for a service, add it to the command line in the service file)"},
		"windows": {`"C:\HOPS 2\data"`, `start it with --data "C:\HOPS 2\data" (for a service you set up with NSSM, add it to the service's arguments in NSSM)`},
		"darwin":  {"'/Users/sam/my hops/data'", "start it with --data '/Users/sam/my hops/data' (for a service that you wrote yourself, add it to the command in its .plist file)"},
	} {
		if got := startOnData(goos, c.data); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", goos, got, c.want)
		}
	}
}
