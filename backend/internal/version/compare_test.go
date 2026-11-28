package version

import "testing"

// Task 199: the safety backup at every upgrade compares the running HOPS with
// the version that last ran on the data.
func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"3.2.0", "3.2.0", 0},
		{"3.2.1", "3.2.0", 1},
		{"3.2.0", "3.2.1", -1},
		{"3.10.0", "3.9.9", 1},
		{"4.0.0", "3.99.99", 1},
		{"3.2.0", "3.2.0-rc1", 1},
		{"3.2.0-rc1", "3.2.0", -1},
		{"3.2.0-rc2", "3.2.0-rc1", 1},
		{"3.2.0-dev.124.0aaaaaaa", "3.2.0-dev.123.ffffffff", 1},
		{"3.2.0-dev.9.aaaaaaaa", "3.2.0-dev.10.aaaaaaaa", -1},
		{"3.2.0-dev.10.aaaaaaaa", "3.2.0-dev.10.aaaaaaaa", 0},
		{"3.2.0-dev.10", "3.2.0-dev.10.aaaaaaaa", -1},
		{"3.2.0-rc1", "3.2.0-dev.10.aaaaaaaa", 1}, // "rc" sorts after "dev"
	}
	for _, c := range cases {
		got, err := Compare(c.a, c.b)
		if err != nil {
			t.Errorf("Compare(%q, %q): %v", c.a, c.b, err)
			continue
		}
		if got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	for _, bad := range []string{"", "3.2", "x.y.z", "3.2.0-", "v3.2.0", "3.2.0.1", "-1.2.3", "3.2.0-rc..1"} {
		if _, err := Compare("3.2.0", bad); err == nil {
			t.Errorf("Compare(3.2.0, %q) took it as a version", bad)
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
