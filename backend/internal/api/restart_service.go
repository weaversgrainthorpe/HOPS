package api

import (
	"os"
	"path"
	"strings"
)

// systemdUnit is the systemd service HOPS runs as ("hops", "hops-staging"), or "" when it doesn't run as a
// systemd service or the name can't be read. Pages that tell the admin how to restart HOPS use it, so
// they name the real service and never guess one. A variable so tests can set it.
var systemdUnit = func() string {
	// systemd sets INVOCATION_ID for every service it starts; without it HOPS isn't a systemd service
	// (started by hand, Docker, Windows), even if its cgroup path happens to name one.
	if os.Getenv("INVOCATION_ID") == "" {
		return ""
	}
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return ""
	}
	return unitFromCgroup(string(b))
}

// unitFromCgroup finds the service in /proc/self/cgroup: cgroup v2 ("0::/system.slice/hops-staging.service")
// or v1 ("1:name=systemd:/system.slice/hops.service"). The name is returned without ".service"; ""
// when no line names a service.
func unitFromCgroup(cgroup string) string {
	for _, line := range strings.Split(cgroup, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		// v1 has a line per controller: only the systemd one (or the unified v2 line) names the unit.
		if parts[0] != "0" && parts[1] != "name=systemd" {
			continue
		}
		for p := parts[2]; p != "/" && p != "." && p != ""; p = path.Dir(p) {
			if base := path.Base(p); strings.HasSuffix(base, ".service") {
				name := strings.TrimSuffix(base, ".service")
				if validUnitName(name) {
					return name
				}
				return ""
			}
		}
	}
	return ""
}

// validUnitName: only the characters systemd allows in a unit name, so the name is safe to show as a command.
func validUnitName(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, c := range s {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(":-_.\\@", c)
		if !ok {
			return false
		}
	}
	return true
}

// restartRuntime says how this HOPS runs, for the pages that tell the admin how to restart it by hand:
// in a container, and the systemd service's name when it is one.
func restartRuntime() map[string]any {
	rt := map[string]any{"container": inContainer()}
	if u := systemdUnit(); u != "" {
		rt["systemdUnit"] = u
	}
	return rt
}
