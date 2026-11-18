package discovery

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Task 72 (plain words 7.1, 7.2, guards 2 and 3): what a running scan says
// (its phase) and its warnings are plain words: no scan-tool jargon and no
// raw Go error. The raw error goes to the log; plainerr.Reason names the cause.
func TestScanPhasesAndWarningsArePlain(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`(setPhase|addWarning)\(|warnings = append\(|return append\(warnings,|\[\]string\{"`)
	jargon := regexp.MustCompile(`"[^"]*\b(ARP|mDNS|SSDP|UPnP|SNMP|AXFR|PTR|IGD|resolv\.conf|enumeration|zone transfer|hosts?|Probing)\b[^"]*"`)
	rawErr := regexp.MustCompile(`err\.Error\(\)|%v", [^)]*\berr\b|firstErr\)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !call.MatchString(l) {
				continue
			}
			// A call's text may run onto the next two lines.
			text := strings.Join(lines[i:min(i+3, len(lines))], " ")
			if m := jargon.FindString(text); m != "" {
				t.Errorf("%s:%d a scan phase or warning uses jargon: %s", f, i+1, m)
			}
			if rawErr.MatchString(text) {
				t.Errorf("%s:%d a scan phase or warning carries a raw error: %s", f, i+1, strings.TrimSpace(l))
			}
		}
	}
}
