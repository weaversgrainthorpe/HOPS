package converters

import (
	"strings"
	"testing"
)

// Task 5.A6b (O4): a Homer group and a Dashy section with no name become a folder named as HOPS names a new folder
// made in edit mode ("New folder", the browser's blankFolder), by one rule for both formats; a blank name (spaces) is
// no name. Neither is a line of the import's list, as before: the file had no name to lose, and the folder's name
// says what it is.
func TestNamelessGroupAndSectionAreNamedAsANewFolder(t *testing.T) {
	for _, f := range []struct {
		format string
		file   string
		conv   func([]byte) ([]byte, []Note, error)
	}{
		{"Homer", "title: T\nservices:\n  - items:\n      - name: A\n        url: https://a.example.lan\n  - name: \"  \"\n    items:\n      - name: B\n        url: https://b.example.lan\n", ConvertFromHomer},
		{"Dashy", "pageInfo:\n  title: T\nsections:\n  - items:\n      - title: A\n        url: https://a.example.lan\n  - name: \"  \"\n    items:\n      - title: B\n        url: https://b.example.lan\n", ConvertFromDashy},
	} {
		t.Run(f.format, func(t *testing.T) {
			d, notes := convertFixtureBytes(t, []byte(f.file), f.conv)
			var names []string
			for _, g := range d.Tabs[0].Groups {
				names = append(names, g.Name)
			}
			if strings.Join(names, "|") != "New folder|New folder" {
				t.Errorf("folders %q, want both named %q", names, "New folder")
			}
			for _, n := range notes {
				if strings.Contains(n, "New folder") {
					t.Errorf("a line names the folder: %s", n)
				}
			}
		})
	}
}
