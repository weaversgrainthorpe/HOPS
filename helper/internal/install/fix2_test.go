package install

import (
	"os"
	"path/filepath"
	"testing"
)

// N-M3: an actions folder that IS the helper's folder (from settings made
// before the chooser refused it) is never deleted, nor a file of the
// person's whose name only differs in case from one of the helper's.
func TestUninstallNeverDeletesTheActionsFolderItself(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(f.configDir, "settings.json"), []byte(`{"folder":`+strconvQuote(f.configDir)+`}`), 0o600)
	os.WriteFile(filepath.Join(f.configDir, "Helper.log"), []byte("mine"), 0o600)
	res, err := in.Uninstall()
	if err != nil {
		t.Fatal(err)
	}
	if res.Folder != f.configDir {
		t.Errorf("Folder = %q", res.Folder)
	}
	if st, err := os.Stat(f.configDir); err != nil || !st.IsDir() {
		t.Fatalf("the actions folder (the helper's own folder) was deleted: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(f.configDir, "Helper.log")); err != nil || string(b) != "mine" {
		t.Errorf("the person's Helper.log was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.configDir, "helper.lock")); err == nil {
		t.Error("the helper's own lock file was left")
	}
}

// An empty actions folder inside the helper's folder keeps that folder.
func TestUninstallKeepsTheFolderHoldingAnEmptyActionsFolder(t *testing.T) {
	in, f := setup(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(f.configDir, "actions")
	os.MkdirAll(inside, 0o755)
	os.WriteFile(filepath.Join(f.configDir, "settings.json"), []byte(`{"folder":`+strconvQuote(inside)+`}`), 0o600)
	if _, err := in.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(inside); err != nil {
		t.Errorf("empty actions folder deleted: %v", err)
	}
}

// N-I1: on Windows only the UAC-split elevated token ("Run as
// administrator" with UAC on) is refused; with UAC off, or the built-in
// Administrator, the token type is Default and a per-user install works.
func TestElevationDecision(t *testing.T) {
	for typ, want := range map[uint32]bool{1: false, 2: true, 3: false, 0: false} {
		if got := refuseElevationType(typ); got != want {
			t.Errorf("type %d: refuse %v, want %v", typ, got, want)
		}
	}
}

// N-M6: cleaning the install folder removes the helper's stray temp copies
// and names whatever else is left.
func TestCleanInstallFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "HOPS helper")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, ".hops-helper-123.new"), nil, 0o600)
	if err := cleanInstallFolder(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("folder still there: %v", err)
	}
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600)
	err := cleanInstallFolder(dir)
	if err == nil || !contains(err.Error(), filepath.Join(dir, "notes.txt")) {
		t.Errorf("err = %v, want it to name notes.txt", err)
	}
	if _, serr := os.Stat(filepath.Join(dir, "notes.txt")); serr != nil {
		t.Error("the person's file was removed")
	}
}
