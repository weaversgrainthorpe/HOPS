package api

import (
	"testing"
)

func TestUnitFromCgroup(t *testing.T) {
	sys := func(n string) serviceUnit { return serviceUnit{Name: n} }
	cases := map[string]serviceUnit{
		"0::/system.slice/hops-staging.service\n":                                            sys("hops-staging"),
		"0::/system.slice/hops.service/child\n":                                          sys("hops"),
		"12:cpu:/foo\n1:name=systemd:/system.slice/hops-test.service":                    sys("hops-test"),
		"12:cpu:/system.slice/other.service\n1:name=systemd:/user.slice/session-3.scope": {},
		"0::/user.slice/user-1000.slice/session-1443.scope\n":                            {},
		"0::/\n":                            {},
		"":                                  {},
		"0::/system.slice/bad name.service": {},
		// A per-user service: systemctl --user, never sudo.
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/hops.service": {Name: "hops", User: true},
		// A shell that inherited INVOCATION_ID: the user manager itself is never offered (restarting it ends the session).
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-org.gnome.Terminal.slice/vte-spawn-1.scope": {},
		"0::/user.slice/user-1000.slice/user@1000.service":                                                          {},
		"0::/user.slice/user-1000.slice/user@1000.service/init.scope":                                               {},
		// Only the leaf or its direct parent: a service further up is not this process's.
		"0::/system.slice/hops.service/a/b": {},
	}
	for in, want := range cases {
		if got := unitFromCgroup(in); got != want {
			t.Errorf("unitFromCgroup(%q) = %+v, want %+v", in, got, want)
		}
	}
}

// The settings list and the backups list both say which systemd service HOPS runs as, when it is
// one, so the pages name the real service and never guess (Task 62).
func TestRestartRuntimeNamesTheService(t *testing.T) {
	for _, u := range []serviceUnit{{Name: "hops-staging"}, {}, {Name: "hops", User: true}} {
		unit := u.Name
		old := systemdUnit
		systemdUnit = func() serviceUnit { return u }
		router, db := setupTestRouter(t)
		seed(t, db)
		c := newClient(t, router)
		for _, path := range []string{"/api/settings", "/api/backups"} {
			code, resp := c.do("GET", path, nil)
			rt, _ := resp["runtime"].(map[string]any)
			if code != 200 || rt == nil {
				t.Fatalf("%s: %d %v", path, code, resp)
			}
			got, has := rt["systemdUnit"]
			if unit == "" && has {
				t.Errorf("%s: systemdUnit %v reported when HOPS isn't a service", path, got)
			}
			if unit != "" && got != unit {
				t.Errorf("%s: systemdUnit = %v, want %q", path, got, unit)
			}
			if user, _ := rt["systemdUser"].(bool); user != u.User {
				t.Errorf("%s: systemdUser = %v, want %v", path, rt["systemdUser"], u.User)
			}
			if os, _ := rt["os"].(string); os == "" {
				t.Errorf("%s: runtime.os missing: %v", path, rt)
			}
			if _, ok := rt["container"].(bool); !ok {
				t.Errorf("%s: runtime.container missing: %v", path, rt)
			}
		}
		systemdUnit = old
	}
}
