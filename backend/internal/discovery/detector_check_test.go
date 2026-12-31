package discovery

import (
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// CheckDefinition (3.7b b12): what the store can't judge about a detector the admin saves, refused in the edit
// dialog's own words, never a raw regexp or Go error.
func TestADetectorsDefinitionIsCheckedInTheDialogsWords(t *testing.T) {
	ok := func() scanfacts.Detector {
		return scanfacts.Detector{Name: " Lab ", Confidence: "medium", Enabled: true, Ports: []int{80},
			Rules: map[string][]string{scanfacts.RuleTitleContains: {"Lab"}, scanfacts.RuleCertName: {"  lab.example.lan "}}}
	}
	d := ok()
	if err := CheckDefinition(&d, false); err != nil {
		t.Fatalf("a good one: %v", err)
	}
	if d.Name != "Lab" || d.Rules[scanfacts.RuleCertName][0] != "lab.example.lan" {
		t.Errorf("not tidied: %q %q", d.Name, d.Rules[scanfacts.RuleCertName])
	}
	rule := func(kind string, v ...string) func(*scanfacts.Detector) {
		return func(d *scanfacts.Detector) { d.Rules = map[string][]string{kind: v} }
	}
	for _, tc := range []struct {
		name   string
		change func(*scanfacts.Detector)
		want   string
	}{
		{"no name", func(d *scanfacts.Detector) { d.Name = " " }, "give it a name in Name, then save"},
		{"a long name", func(d *scanfacts.Detector) { d.Name = strings.Repeat("x", 201) }, "its name is longer than 200 characters"},
		{"no port", func(d *scanfacts.Detector) { d.Ports = nil }, "add at least one port in Ports"},
		{"a page to open", func(d *scanfacts.Detector) { d.URLPath = "x" }, `the page in "Page to open" must start with /`},
		{"an extra page", func(d *scanfacts.Detector) { d.Rules[scanfacts.RulePath] = []string{"/a/../b"} }, `"/a/../b" can't be used: each page in "Extra pages to check"`},
		{"short page text", rule(scanfacts.RuleBodyContains, "abc"), `each line in "Page text contains" needs at least 4 characters, and "abc" is shorter`},
		{"short title", rule(scanfacts.RuleTitleContains, "ab"), `"Title contains" needs at least 3 characters`},
		{"short certificate name", rule(scanfacts.RuleCertName, " ab "), `"Certificate names" needs at least 4 characters, and "ab" is shorter`},
		{"long certificate name", rule(scanfacts.RuleCertName, strings.Repeat("a", 201)), `"Certificate names" can be at most 200 characters long`},
		{"too many", rule(scanfacts.RuleCertPattern, strings.Split(strings.Repeat("abcd ", 21), " ")[:21]...), `"Certificate patterns" can have at most 20 lines, and it has 21`},
		{"unreadable", rule(scanfacts.RuleBodyPattern, "ab(cd"), `"ab(cd" in "Page text patterns" isn't a pattern HOPS can read`},
		{"matches all", rule(scanfacts.RuleTitlePattern, "x*y*z*"), `"x*y*z*" in "Title patterns" matches every page`},
		{"too complicated", rule(scanfacts.RuleBodyPattern, "[a-z]{1000}x"), "is too complicated for HOPS to check quickly"},
		{"short pattern", rule(scanfacts.RuleCertPattern, "ab"), `"ab" in "Certificate patterns" is shorter than 4 characters`},
		{"long pattern", rule(scanfacts.RuleBodyPattern, strings.Repeat("a", 201)), "is longer than 200 characters"},
		{"header pattern", rule(scanfacts.RuleHeaderPattern, "server"), `each line in "Header patterns" is a header's name, a colon, then a pattern, and "server" isn't`},
		{"header pattern's own", rule(scanfacts.RuleHeaderPattern, "server: .*"), `"server: .*" in "Header patterns" matches every page`},
		{"nothing to match", rule(scanfacts.RulePath, "/x"), "add at least one thing to match: page text, page title, header, pattern or certificate name"},
		{"off and nothing, but new", func(d *scanfacts.Detector) { d.Enabled = false; d.Rules = nil }, "add at least one thing to match"},
	} {
		d := ok()
		tc.change(&d)
		err := CheckDefinition(&d, false)
		var ve *ValidationError
		if !errors.As(err, &ve) || !strings.Contains(ve.Reason, tc.want) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
			continue
		}
		for _, raw := range []string{"regexp", "error parsing", "invalid", "missing"} {
			if strings.Contains(ve.Reason, raw) {
				t.Errorf("%s: the words show %q: %q", tc.name, raw, ve.Reason)
			}
		}
	}
	// Off with nothing to match is kept when the caller allows it (an existing one being renamed or kept off).
	d = ok()
	d.Enabled, d.Rules = false, map[string][]string{scanfacts.RulePath: {"/x"}}
	if err := CheckDefinition(&d, true); err != nil {
		t.Errorf("off with nothing to match, allowed: %v", err)
	}
	d.Enabled = true
	if err := CheckDefinition(&d, true); err == nil {
		t.Error("on with nothing to match passed")
	}
}
