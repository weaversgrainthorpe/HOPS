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
		{"powershell-wrapped Dashy sample", sample, ProblemPowerShell, []string{"PowerShell lines wrapped around it (first and last lines)", "Delete those two lines"}},
		{"powershell, double quotes", []byte("@\"\nsections: []\n\"@\n"), ProblemPowerShell, nil},
		{"not yaml", []byte("title: ok\nbad: [unclosed\n"), ProblemUnreadable, []string{"HOPS couldn't read line", "isn't YAML or JSON"}},
		{"tab-indented", []byte("a:\n\tb: 1\n"), ProblemUnreadable, []string{"line 2 (`b: 1`)"}},
		{"unknown yaml", []byte("hello: world\n"), ProblemNotDashboard, []string{"isn't a dashboard file HOPS knows", "services", "sections", "title and url", `"hello"`}},
		{"other list", []byte(`[{"name":"x"}]`), ProblemNotDashboard, []string{"a list of 1 entries, but not Heimdall's apps"}},
		{"scalar", []byte("42"), ProblemNotDashboard, []string{"a single value"}},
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
