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

func TestPowershellPathIsFixed(t *testing.T) {
	if got := powershellPath(`C:\Windows\System32`); got != `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe` {
		t.Errorf("powershellPath = %s", got)
	}
}
