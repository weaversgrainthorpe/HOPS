package install

import (
	"os"
	"path/filepath"
	"testing"
)

// Cleaning the install folder removes the helper's stray temp copies and
// names whatever else is left.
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

// A stray copy that can't be removed is an error that names it.
func TestRemoveTempCopiesSaysWhatItCouldnt(t *testing.T) {
	dir := t.TempDir()
	stuck := filepath.Join(dir, ".hops-helper-1.old")
	os.MkdirAll(filepath.Join(stuck, "in it"), 0o755) // os.Remove refuses a folder with something in it
	os.WriteFile(filepath.Join(dir, ".hops-helper-2.new"), nil, 0o600)
	if err := removeTempCopies(dir); err == nil || !contains(err.Error(), stuck) {
		t.Errorf("err = %v, want it to name %s", err, stuck)
	}
	if err := cleanInstallFolder(dir); err == nil || !contains(err.Error(), "remove "+stuck) {
		t.Errorf("cleaning: err = %v, want why %s is left", err, stuck)
	}
	if _, err := os.Stat(filepath.Join(dir, ".hops-helper-2.new")); !os.IsNotExist(err) {
		t.Errorf("the other copy is still there: %v", err)
	}
}

func TestPowershellPathIsFixed(t *testing.T) {
	if got := powershellPath(`C:\Windows\System32`); got != `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe` {
		t.Errorf("powershellPath = %s", got)
	}
}
