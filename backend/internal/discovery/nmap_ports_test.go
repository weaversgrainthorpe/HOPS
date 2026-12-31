package discovery

import (
	"fmt"
	"strings"
	"testing"
)

// Task 9.11, A11-06: an nmap file's open port is a web one when a built-in detector looks for its app there (n8n's 5678,
// which nmap calls "rrac"): it is checked, never counted as something other than a web page.
func TestExtractNmapBuiltInDetectorPortsAreWebPorts(t *testing.T) {
	line := func(port int) string {
		return fmt.Sprintf("# Nmap 7.95 scan initiated as: nmap -oG x 192.0.2.50\nHost: 192.0.2.50 ()\tPorts: %d/open/tcp//rrac///\n", port)
	}
	if ex := ExtractAddresses(line(5678)); fmt.Sprint(hostPorts(ex)) != "[|192.0.2.50|5678|]" || ex.NmapOther != 0 {
		t.Errorf("5678: got %s and %d other", hostPorts(ex), ex.NmapOther)
	}
	for _, d := range BuiltInDefinitions() {
		for _, p := range d.Ports {
			if ex := ExtractAddresses(line(p)); len(ex.Addresses) != 1 {
				t.Errorf("%s: port %d isn't checked", d.Name, p)
			}
		}
	}
	// A service that is no web page is still counted, by its port or by its name.
	ex := ExtractAddresses(strings.ReplaceAll(line(22), "rrac", "ssh"))
	if len(ex.Addresses) != 0 || ex.NmapOther != 1 {
		t.Errorf("22: got %s and %d other", hostPorts(ex), ex.NmapOther)
	}
}
