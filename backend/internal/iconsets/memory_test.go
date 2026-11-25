package iconsets

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// memChild marks the child process that measures (process env for the test only, never a setting).
const memChild = "HOPS_ICONSETS_MEMORY_CHILD"

// Review RR1: a set costs next to nothing to use, and the first icon is quick. Measured in a child
// process of this test binary, so no set is open and no block is cached yet (other tests in this
// run don't count), with no test-only hook in the product code. Uses only Prefixes and Subset, the
// same as the old whole-set code had, so the same test shows that code keeping ~10 MB.
func TestMemoryAndFirstIcon(t *testing.T) {
	if os.Getenv(memChild) == "1" {
		measureFirstIcons()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMemoryAndFirstIcon$", "-test.count=1")
	cmd.Env = append(os.Environ(), memChild+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the measuring child failed: %v\n%s", err, out)
	}
	var kept, micros int64
	found := false
	for _, line := range strings.Split(string(out), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "MEM-KEPT "); ok {
			f := strings.Fields(rest)
			if len(f) == 2 {
				kept, _ = strconv.ParseInt(f[0], 10, 64)
				micros, _ = strconv.ParseInt(f[1], 10, 64)
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("the child printed no measurement (it couldn't check):\n%s", out)
	}
	t.Logf("first icons from all five sets, in a fresh process: %d µs; heap kept %d bytes", micros, kept)
	if kept > 1<<20 {
		t.Errorf("%d bytes kept after the first icons from all five sets (want under 1 MB)", kept)
	}
	if micros > 500_000 {
		t.Errorf("the first icons took %d µs (want well under half a second)", micros)
	}
}

func measureFirstIcons() {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	for _, p := range Prefixes {
		if _, err := Subset(p, []string{"github", "server", "house"}); err != nil {
			fmt.Println("MEM-ERROR", err)
			os.Exit(1)
		}
	}
	took := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	fmt.Printf("MEM-KEPT %d %d\n", int64(after.HeapAlloc)-int64(before.HeapAlloc), took.Microseconds())
}
