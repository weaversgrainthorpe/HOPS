package hopsfind

import "path/filepath"

// DataDirBeside is the "data" folder next to exe, following a symlink to the
// real program first.
func DataDirBeside(exe string) (string, error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(real), "data"), nil
}
