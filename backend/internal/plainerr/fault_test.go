package plainerr

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review 3.6e-g H6 (tenet 12, R28): "this is a fault in HOPS, not something you did" is said one way, written once
// (FaultInHOPS); no other Go file types it, nor its older forms ("not anything you …").
func TestAFaultInHOPSIsSaidOneWayWrittenOnce(t *testing.T) {
	if FaultInHOPS != "This is a fault in HOPS, not something you did" {
		t.Fatalf("FaultInHOPS = %q", FaultInHOPS)
	}
	typed := []string{"fault in hops, not something you did", "fault in hops, not anything you"}
	var bad []string
	read := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") ||
			p == filepath.Join("..", "plainerr", "plainerr.go") {
			return nil
		}
		raw, err := os.ReadFile(p) // #nosec G304 -- HOPS's own source, walked from this package
		if err != nil {
			return err
		}
		read++
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, w := range typed {
				if strings.Contains(strings.ToLower(line), w) {
					bad = append(bad, p+":"+itoa(i+1))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 200 {
		t.Fatalf("read only %d Go files", read)
	}
	if len(bad) > 0 {
		t.Fatalf("typed by hand instead of FaultInHOPS: %v", bad)
	}
}

func itoa(n int) string {
	var b []byte
	for {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
		if n == 0 {
			return string(b)
		}
	}
}
