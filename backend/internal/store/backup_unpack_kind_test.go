package store

import (
	"io/fs"
	"testing"
)

// R19-3: a backup in a OneDrive folder is a plain file. Windows marks such a file, and Go then calls it irregular.
func TestPlainBackupKinds(t *testing.T) {
	for mode, want := range map[fs.FileMode]bool{
		0o600:                         true,
		fs.ModeIrregular | 0o600:      true,
		fs.ModeDir | 0o700:            false,
		fs.ModeNamedPipe | 0o600:      false,
		fs.ModeSocket | 0o600:         false,
		fs.ModeDevice | 0o600:         false,
		fs.ModeDir | fs.ModeIrregular: false,
	} {
		if got := isPlainFile(mode); got != want {
			t.Errorf("%v: plain %v, want %v", mode, got, want)
		}
	}
}
