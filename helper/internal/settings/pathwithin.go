package settings

import (
	"path/filepath"
	"runtime"
	"strings"
)

// PathWithin reports whether child is parent or inside it, as goos compares
// paths: on Windows and macOS case-insensitively (as their disks are by
// default; a case-sensitive Mac disk is rare, and there this errs towards
// "inside"). On this system both paths are
// first made absolute with links followed (as far as they exist).
func PathWithin(goos, child, parent string) bool {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	norm := func(p string) string {
		if goos == runtime.GOOS {
			p = resolve(p)
		}
		p = strings.TrimRight(p, sep)
		if goos == "windows" || goos == "darwin" {
			p = strings.ToLower(p)
		}
		return p
	}
	c, p := norm(child), norm(parent)
	return c == p || strings.HasPrefix(c, p+sep)
}

// resolve makes p absolute and follows links in the longest part of it
// that exists.
func resolve(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}
