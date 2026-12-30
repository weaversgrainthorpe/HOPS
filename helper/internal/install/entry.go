package install

// The Windows parts that are plain values, with no build tag so they are
// unit-tested on Linux: cleaning the install folder, and setting the
// installed copy aside when it uninstalls itself.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cleanInstallFolder removes the helper's stray temp copies
// (removeTempCopies) from the Windows install folder, then the folder if that
// leaves it empty. Anything else is the person's: it is kept, and the error
// names it.
func cleanInstallFolder(dir string) error {
	removeTempCopies(dir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return os.Remove(dir)
	}
	return othersLeft(dir, entries, "")
}

// othersLeft names what is in dir besides the file at except; nil if nothing.
func othersLeft(dir string, entries []os.DirEntry, except string) error {
	var left []string
	for _, e := range entries {
		if p := filepath.Join(dir, e.Name()); p != except {
			left = append(left, p)
		}
	}
	if len(left) == 0 {
		return nil
	}
	return fmt.Errorf("these are left, for you to delete: %s", strings.Join(left, ", "))
}

// removeTempCopies removes from dir .hops-helper-*.new (an install stopped
// mid-copy) and .hops-helper-*.old (an uninstall this computer hasn't
// restarted since).
func removeTempCopies(dir string) {
	for _, kind := range []string{"new", "old"} {
		matches, _ := filepath.Glob(filepath.Join(dir, ".hops-helper-*."+kind))
		for _, m := range matches {
			os.Remove(m)
		}
	}
}

// removeAtRestart has Windows delete the program at binary, which is running
// (so it can't be deleted now), and its folder, when this computer next
// restarts. The program is renamed first: one installed again before that
// restart is then not the one deleted, and keeps the folder, which Windows
// deletes only when it is empty. The person's own files in it are named, as
// cleanInstallFolder does. goes: the program is Windows' to delete then,
// whatever else err says.
func removeAtRestart(binary string, atRestart func(string) error) (goes bool, err error) {
	dir := filepath.Dir(binary)
	removeTempCopies(dir)
	aside := filepath.Join(dir, fmt.Sprintf(".hops-helper-%d.old", os.Getpid()))
	if err := os.Rename(binary, aside); err != nil {
		return false, fmt.Errorf("removing %s: %w", binary, err)
	}
	if err := errors.Join(atRestart(aside), atRestart(dir)); err != nil {
		return false, fmt.Errorf("having Windows delete its program at the next restart: %w; this is left, for you to delete once this computer has restarted: %s", err, dir)
	}
	if entries, err := os.ReadDir(dir); err != nil {
		return true, fmt.Errorf("removing %s: %w", dir, err)
	} else if err := othersLeft(dir, entries, aside); err != nil {
		return true, fmt.Errorf("removing %s: %w", dir, err)
	}
	return true, nil
}

// windowsDir is the folder of a Windows path.
func windowsDir(p string) string {
	if i := strings.LastIndexByte(p, '\\'); i > 0 {
		return p[:i]
	}
	return p
}

// psQuote is a PowerShell single-quoted literal.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// powershellPath is Windows PowerShell under the System folder, never
// found through PATH.
func powershellPath(system string) string {
	return strings.TrimRight(system, `\`) + `\WindowsPowerShell\v1.0\powershell.exe`
}
