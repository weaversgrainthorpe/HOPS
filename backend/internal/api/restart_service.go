package api

import (
	"os"
	goruntime "runtime"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// serviceUnit is the systemd service HOPS runs as.
type serviceUnit struct {
	// Name without ".service" ("hops", "hops-test").
	Name string
	// User: a per-user service (systemctl --user), not one of the system's.
	User bool
}

// systemdUnit is the systemd service HOPS runs as, or the zero value when it doesn't run as a systemd
// service or the name can't be read safely. Pages that tell the admin how to restart HOPS use it, so
// they name the real service and never guess one. A variable so tests can set it.
var systemdUnit = func() serviceUnit {
	// systemd sets INVOCATION_ID for every service it starts; without it HOPS isn't a systemd service
	// (started by hand, Docker, Windows), even if its cgroup path happens to name one.
	if os.Getenv("INVOCATION_ID") == "" { // config-guard: allow Systemd sets this for its own services; it is process environment, not a setting.
		return serviceUnit{}
	}
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return serviceUnit{}
	}
	return unitFromCgroup(string(b))
}

// unitFromCgroup finds the service in /proc/self/cgroup: cgroup v2 ("0::/system.slice/hops-test.service")
// or v1 ("1:name=systemd:/system.slice/hops.service"). Only the leaf, or its direct parent (a service
// with a sub-group), counts. A user manager (user@1000.service) is never one: restarting it would end
// that user's whole session, which a shell inheriting INVOCATION_ID could otherwise suggest. A service
// under a user manager is reported as a user service (systemctl --user, no sudo).
func unitFromCgroup(cgroup string) serviceUnit {
	for _, line := range strings.Split(cgroup, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		// v1 has a line per controller: only the systemd one (or the unified v2 line) names the unit.
		if parts[0] != "0" && parts[1] != "name=systemd" {
			continue
		}
		var els []string
		for _, e := range strings.Split(parts[2], "/") {
			if e != "" {
				els = append(els, e)
			}
		}
		for i := len(els) - 1; i >= 0 && i >= len(els)-2; i-- {
			if !strings.HasSuffix(els[i], ".service") {
				continue
			}
			name := strings.TrimSuffix(els[i], ".service")
			if strings.HasPrefix(name, "user@") || !validUnitName(name) {
				return serviceUnit{}
			}
			user := false
			for _, up := range els[:i] {
				if strings.HasPrefix(up, "user@") && strings.HasSuffix(up, ".service") {
					user = true
				}
			}
			return serviceUnit{Name: name, User: user}
		}
		return serviceUnit{}
	}
	return serviceUnit{}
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
// its operating system, in a container, and the systemd service's name when it is one.
func restartRuntime() store.RestartRuntime {
	rt := store.RestartRuntime{Container: inContainer(), Os: goruntime.GOOS}
	if u := systemdUnit(); u.Name != "" {
		rt.SystemdUnit, rt.SystemdUser = u.Name, u.User
	}
	return rt
}
