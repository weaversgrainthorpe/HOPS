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
