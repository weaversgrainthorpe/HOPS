package converters

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestDetectFormat(t *testing.T) {
	v3 := `{"format":"hops-export","schemaVersion":3,"config":{"dashboards":[]}}`
	v3yaml := "format: hops-export\nschemaVersion: 3\nconfig:\n  dashboards: []\n"
	cases := []struct{ name, in, want string }{
		{"v3 json", v3, "hops-v3"},
		{"v3 yaml", v3yaml, "hops-v3"},
		{"v2 hops", `{"dashboards":[]}`, "hops"},
		{"wrong version", `{"format":"hops-export","schemaVersion":4,"config":{}}`, ""},
		{"homer", "services: []\n", "homer"},
		{"dashy", "sections: []\n", "dashy"},
		{"heimdall", `[{"title":"a","url":"b"}]`, "heimdall"},
	}
	for _, tc := range cases {
		got, err := DetectFormat([]byte(tc.in))
		if tc.want == "" {
			if err == nil {
				t.Errorf("%s: want error, got %q", tc.name, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestDetectFormat_RealV2Exports(t *testing.T) {
	for _, f := range []string{"real_sample.json", "real_weavers.json"} {
		data, err := os.ReadFile("../configdoc/testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := DetectFormat(data); err != nil || got != "hops" {
			t.Errorf("%s: %q, %v", f, got, err)
		}
	}
}

// Why a file can't be placed: three plain reasons, never "unknown format" (Task 144).
func TestDetectFormatProblems(t *testing.T) {
	sample, err := os.ReadFile("testdata/dashy-sample-powershell.yml")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		in      []byte
		problem FormatProblem
		want    []string
	}{
		{"powershell-wrapped Dashy sample", sample, ProblemPowerShell, []string{"PowerShell lines wrapped around it (first and last lines)", "Delete those 2 lines"}},
		{"powershell, double quotes", []byte("@\"\nsections: []\n\"@\n"), ProblemPowerShell, nil},
		{"not yaml", []byte("title: ok\nbad: [unclosed\n"), ProblemUnreadable, []string{"HOPS couldn't read line", "isn't YAML or JSON"}},
		{"tab-indented", []byte("a:\n\tb: 1\n"), ProblemUnreadable, []string{"line 2 (`b: 1`)"}},
		{"unknown yaml", []byte("hello: world\n"), ProblemNotDashboard, []string{"isn't a dashboard file HOPS knows", "services", "sections", "title and url", `"hello"`}},
		{"other list", []byte(`[{"name":"x"}]`), ProblemNotDashboard, []string{"This file is a list, but not of Heimdall's apps."}},
		{"other list of two", []byte(`[{"name":"x"},{"name":"y"}]`), ProblemNotDashboard, []string{"This file is a list, but not of Heimdall's apps."}},
		{"scalar", []byte("42"), ProblemNotDashboard, []string{"it holds only a number, not a dashboard file"}},
		{"empty map", []byte("{}"), ProblemEmpty, []string{"empty"}},
		{"empty list", []byte("[]"), ProblemEmpty, []string{"empty list"}},
		{"only comments", []byte("# nothing\n"), ProblemEmpty, []string{"empty"}},
		{"blank", []byte("  \n"), ProblemEmpty, []string{"empty"}},
	}
	for _, c := range cases {
		_, err := DetectFormat(c.in)
		var fe *FormatError
		if !errors.As(err, &fe) {
			t.Errorf("%s: %v, want a FormatError", c.name, err)
			continue
		}
		if fe.Problem != c.problem {
			t.Errorf("%s: problem %d, want %d (%s)", c.name, fe.Problem, c.problem, fe)
		}
		for _, w := range c.want {
			if !strings.Contains(fe.Error(), w) {
				t.Errorf("%s: %q lacks %q", c.name, fe, w)
			}
		}
	}
	// The same file without its two PowerShell lines is a Dashy file.
	lines := strings.Split(strings.TrimSpace(string(sample)), "\n")
	if f, err := DetectFormat([]byte(strings.Join(lines[1:len(lines)-1], "\n"))); err != nil || f != "dashy" {
		t.Errorf("unwrapped: %q %v", f, err)
	}
}

// A file that converts to no tiles is empty, said plainly, never an empty dashboard (review I5).
func TestConvertEmptyIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		conv func([]byte) ([]byte, []Note, error)
		want string
	}{
		"homer, no services":   {"title: x\nservices: []\n", ConvertFromHomer, "no services with links"},
		"homer, empty service": {"title: x\nservices:\n  - name: A\n    items: []\n", ConvertFromHomer, "no services with links"},
		"dashy, no sections":   {"pageInfo:\n  title: x\nsections: []\n", ConvertFromDashy, "no sections with links"},
		"dashy, widgets only":  {"sections:\n  - name: W\n    widgets:\n      - type: clock\n", ConvertFromDashy, "only widgets"},
	} {
		if c.conv == nil {
			continue
		}
		_, _, err := c.conv([]byte(c.in))
		var fe *FormatError
		if !errors.As(err, &fe) || fe.Problem != ProblemEmpty || !strings.Contains(fe.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A Heimdall database with no apps (only its home pseudo-tag).
	db := emptyDatabase(t, heimdallItemsSQL+`; CREATE TABLE item_tag (item_id int, tag_id int);
		INSERT INTO items (id, title, url, pinned, type) VALUES (0, 'app.dashboard', '', 0, 1)`)
	_, _, err := ConvertFromHeimdallSQLite(db)
	var fe *FormatError
	if !errors.As(err, &fe) || fe.Problem != ProblemEmpty || !strings.Contains(fe.Error(), "Heimdall database") {
		t.Errorf("empty Heimdall database: %v", err)
	}
}

// Task 157: convertIcon gives HOPS's own copy for a Dashboard Icons address it ships (as hl- does);
// any other address (another host, a name not shipped) stays a web address, copied in later.
func TestConvertIconDashboardIconsAddress(t *testing.T) {
	for _, c := range []struct{ ref, wantURL string }{
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/jellyfin.png", "/api/icons/dashboard/jellyfin.svg"},
		{"https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons@main/webp/plex.webp?x=1", "/api/icons/dashboard/plex.svg"},
		{"https://raw.githubusercontent.com/homarr-labs/dashboard-icons/main/svg/proxmox.svg", "/api/icons/dashboard/proxmox.svg"},
		{"https://icons.example.com/png/jellyfin.png", "https://icons.example.com/png/jellyfin.png"},
		{"https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/not-shipped-anywhere.png", "https://cdn.jsdelivr.net/gh/walkxcode/dashboard-icons/png/not-shipped-anywhere.png"},
	} {
		icon, iconURL, ok := convertIcon(c.ref)
		if !ok || icon != "" || iconURL != c.wantURL {
			t.Errorf("%q: %q %q %v, want %q", c.ref, icon, iconURL, ok, c.wantURL)
		}
	}
}
