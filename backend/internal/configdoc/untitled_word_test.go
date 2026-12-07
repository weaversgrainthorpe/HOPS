package configdoc

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Review 3.6c list r14, R14-6 (tenet 12, shared, not copied): the word for a thing with no name is decided in one
// place in the server, configdoc.Untitled; no other Go file (tests aside) writes "Untitled" in its code.
func TestUntitledIsDecidedInOnePlace(t *testing.T) {
	root := filepath.Join("..", "..") // backend/
	read := 0
	var saying []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		read++
		if filepath.ToSlash(p) == "../../internal/configdoc/untitled.go" {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			code := strings.TrimSpace(line)
			if strings.HasPrefix(code, "//") {
				continue
			}
			if j := strings.Index(code, " // "); j >= 0 {
				code = code[:j]
			}
			// Review 3.6c list r15, R15-5: nor a quoted phrase that starts with the word ("Untitled dashboard").
			if strings.Contains(code, `"Untitled"`) || strings.Contains(code, `"Untitled `) {
				saying = append(saying, filepath.ToSlash(p)+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("untitled word: read %d Go files under backend/", read)
	if read < 300 {
		t.Fatalf("read only %d Go files", read)
	}
	for _, s := range saying {
		t.Errorf("decides \"Untitled\" itself (use configdoc.Untitled): %s", s)
	}
}
