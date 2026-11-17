package api

import (
	"testing"
)

func TestUnitFromCgroup(t *testing.T) {
	cases := map[string]string{
		"0::/system.slice/hops-staging.service\n":                                            "hops-staging",
		"0::/system.slice/hops.service/child\n":                                          "hops",
		"12:cpu:/foo\n1:name=systemd:/system.slice/hops-test.service":                    "hops-test",
		"12:cpu:/system.slice/other.service\n1:name=systemd:/user.slice/session-3.scope": "",
		"0::/user.slice/user-1000.slice/session-1443.scope\n":                            "",
		"0::/\n":                            "",
		"":                                  "",
		"0::/system.slice/bad name.service": "",
	}
	for in, want := range cases {
		if got := unitFromCgroup(in); got != want {
			t.Errorf("unitFromCgroup(%q) = %q, want %q", in, got, want)
		}
	}
}

// The settings list and the backups list both say which systemd service HOPS runs as, when it is
// one, so the pages name the real service and never guess (Task 62).
func TestRestartRuntimeNamesTheService(t *testing.T) {
	for _, unit := range []string{"hops-staging", ""} {
		old := systemdUnit
		systemdUnit = func() string { return unit }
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
			if _, ok := rt["container"].(bool); !ok {
				t.Errorf("%s: runtime.container missing: %v", path, rt)
			}
		}
		systemdUnit = old
	}
}
