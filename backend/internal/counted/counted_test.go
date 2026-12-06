package counted

import "testing"

// Review 3.6c list r4, R4-5 (tenet 12, one number style): every count HOPS writes into a message is grouped in
// threes with commas, as the page's formatCount writes it, and a counted noun is "1 tile" / "1,500 tiles".
func TestACountIsWrittenInTheOneNumberStyle(t *testing.T) {
	for n, want := range map[int]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 1500: "1,500", 12345: "12,345",
		1234567: "1,234,567", -1500: "-1,500"} {
		if got := Text(n); got != want {
			t.Errorf("Text(%d) = %q, want %q", n, got, want)
		}
	}
	for _, c := range []struct {
		n    int
		want string
	}{{0, "0 dashboards"}, {1, "1 dashboard"}, {2, "2 dashboards"}, {1500, "1,500 dashboards"}} {
		if got := Words(c.n, "dashboard", "dashboards"); got != c.want {
			t.Errorf("Words(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}
