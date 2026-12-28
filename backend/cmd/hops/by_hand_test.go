package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// On Windows the "can't start" pages name the service HOPS server and give whole lines for PowerShell. On other systems they say what they
// always did.
func TestCantStart_WindowsWords(t *testing.T) {
	win := howByHand("windows")
	for what, c := range map[string]struct{ got, line string }{"stop": {win.stop, "Stop-Service HOPSServer"}, "restart": {win.restart, "Restart-Service HOPSServer"}} {
		for _, want := range []string{"HOPS the way you installed it (for the Windows service HOPS server: open PowerShell as administrator (click Start, type powershell, ", c.line} {
			if !strings.Contains(c.got, want) {
				t.Errorf("%s: %q isn't in %q", what, want, c.got)
			}
		}
	}
	steps := settingsSteps("windows", `C:\ProgramData\HOPS`, `C:\Program Files\HOPS\hops.exe`)
	all := strings.Join(steps, "\n")
	for _, want := range []string{"1. " + win.restart + ". ", "stop HOPS (Stop-Service HOPSServer)", "open PowerShell as administrator", `run & 'C:\Program Files\HOPS\hops.exe' unpack-backup followed by`,
		`run & 'C:\Program Files\HOPS\hops.exe' reset-password and`, "6. Start HOPS (Start-Service HOPSServer) and sign in"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q isn't in\n%s", want, all)
		}
	}
	if strings.Contains(all, "Linux") || strings.Contains(all, "systemctl") {
		t.Errorf("a Windows computer is told about Linux:\n%s", all)
	}
	for _, goos := range []string{"linux", "darwin"} {
		if steps := settingsSteps(goos, "/var/lib/hops", "/opt/hops/hops"); slices.ContainsFunc(steps, func(s string) bool { return strings.Contains(s, "HOPSServer") }) {
			t.Errorf("%s: %q", goos, steps)
		}
	}
	l := selfinstall.Layout{On: selfinstall.Windows}
	if serviceName != l.Service() || serviceLogPath != l.ServiceLog() || !strings.HasPrefix(l.LogFile(), serviceLogFolder+`\`) {
		t.Errorf("HOPS runs as the service %s with its log in %s, and `hops install` makes %s and %s", serviceName, serviceLogPath, l.Service(), l.ServiceLog())
	}
}
