package api

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// The words for restarting HOPS without its pages, on each system HOPS is made for. The lines for Windows and a Mac are
// DEPLOY-DETAILS.md's, under Running as a system service, and name the service that `hops install` makes.
func TestRestartByHand_OnEachSystem(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "DEPLOY-DETAILS.md"))
	if err != nil {
		t.Fatal(err)
	}
	const lead = "restart HOPS on the computer it runs on (if it was installed as a service: "
	for goos, c := range map[string]struct {
		on                  selfinstall.System
		want, line, section string
	}{
		"linux": {selfinstall.Linux, "sudo systemctl restart hops)", "sudo systemctl restart hops", ""},
		"windows": {selfinstall.Windows, `open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes), and type Restart-Service HOPSServer)`,
			"Restart-Service HOPSServer", "### Windows"},
		"darwin": {selfinstall.Mac, "open Terminal (press Cmd+Space, type terminal and press Return), and type sudo launchctl kickstart -k system/lan.hops.server; if it asks for a password, type your Mac's: nothing shows as you type it)",
			"sudo launchctl kickstart -k system/lan.hops.server", "### Mac"},
	} {
		if got := restartByHandOn(goos); got != lead+c.want {
			t.Errorf("%s:\n got %s\nwant %s", goos, got, lead+c.want)
		}
		if name := strings.TrimSuffix((selfinstall.Layout{On: c.on}).Service(), ".service"); !strings.HasSuffix(c.line, name) {
			t.Errorf("%s: `hops install` calls the service %s, not as in %q", goos, name, c.line)
		}
		if c.section == "" { // the guide has no line to restart it on Linux
			continue
		}
		_, in, _ := strings.Cut(string(b), "\n"+c.section+"\n")
		in, _, _ = strings.Cut(in, "\n##")
		if !strings.Contains(in, "\n"+c.line+"\n") {
			t.Errorf("DEPLOY-DETAILS.md, %q, doesn't have the line %s", c.section, c.line)
		}
	}
	if restartByHand != restartByHandOn(runtime.GOOS) {
		t.Errorf("this program says %q", restartByHand)
	}
}
