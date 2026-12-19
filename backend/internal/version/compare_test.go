package version

import "testing"

// Task 199: anything that isn't a HOPS version is refused, never compared.
func TestCompareReleaseRefusesWhatIsntAVersion(t *testing.T) {
	for _, bad := range []string{"", "3.2", "x.y.z", "3.2.0-", "v3.2.0", "3.2.0.1", "-1.2.3", "3.2.0-rc..1"} {
		if _, err := CompareRelease("3.2.0", bad); err == nil {
			t.Errorf("CompareRelease(3.2.0, %q) took it as a version", bad)
		}
	}
}

// Task 199, round 2 (owner, 2026-11-28: "Release number changes only"): an upgrade is a new release
// number; dev and test builds of the same release are the same release.
func TestCompareReleaseAndRelease(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"3.2.0-dev.124.0aaaaaaa", "3.2.0-dev.123.ffffffff", 0},
		{"3.2.0", "3.2.0-rc1", 0},
		{"3.2.0-rc1", "3.1.0", 1},
		{"3.2.1", "3.2.0", 1},
		{"3.3.0-dev.1.aaaaaaaa", "3.2.9", 1},
		{"3.2.0", "3.2.1-rc1", -1},
	}
	for _, c := range cases {
		got, err := CompareRelease(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("CompareRelease(%q, %q) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := CompareRelease("3.2.0", "banana"); err == nil {
		t.Error("banana is a release")
	}
	for in, want := range map[string]string{"3.2.0-dev.12.0a1b2c3d": "3.2.0", "3.2.1": "3.2.1", "3.2.0-rc1": "3.2.0", "banana": ""} {
		if got := Release(in); got != want {
			t.Errorf("Release(%q) = %q, want %q", in, got, want)
		}
	}
}
